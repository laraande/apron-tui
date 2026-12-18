package ui

import (
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// The tests feed a shell session events by hand. A session sends the
// sidebar's rooms as a RoomList, just before the event that changed them,
// if any (internal/client/roomlist.go); sideSim stands in for that part of each
// server's session: feed shows it every event it passes on, and passes on
// the RoomList it would send first. Its rules are the session's, and a
// new session's sideSim starts from the rooms shown, as connect seeds it.

// roomsUpdated is a room_update's change to the joined rooms, which a
// session sends as a RoomList alone; feed takes it in a simMsg.
type roomsUpdated struct {
	Joined, Updated []client.Room
	Left            []string
}

// threadChanged is a thread's ◦ mark (client.RoomRow.Changed).
type threadChanged struct {
	RoomID  string
	Changed bool
}

// simMsg is a change of server i's rooms that comes only in a RoomList.
type simMsg struct {
	i  int
	ev any
}

// sideSim is server i's rooms as its session keeps them for RoomList.
type sideSim struct {
	// sess is the session it stands in for: a new one starts from the
	// rooms shown, as connect seeds it (client.Session.SeedRooms).
	sess                   *client.Session
	rows                   map[string]*client.RoomRow
	listed, live, hasRooms bool
	sent                   client.RoomList
}

// sims are the sideSims of each shell the tests feed, by server.
var sims = map[*Shell]map[int]*sideSim{}

// simOf is the sideSim of server i's session; a new session's starts
// from the rooms m shows.
func simOf(m *Shell, i int) *sideSim {
	if sims[m] == nil {
		sims[m] = map[int]*sideSim{}
	}
	var sess *client.Session
	if i >= 0 && i < len(m.servers) {
		sess = m.servers[i].session
	}
	if s := sims[m][i]; s != nil && s.sess == sess {
		return s
	}
	s := &sideSim{sess: sess}
	if sess != nil {
		s.seed(m.servers[i].roomList())
	}
	sims[m][i] = s
	return s
}

// seed is sidebar.seed.
func (s *sideSim) seed(rl client.RoomList) {
	s.rows, s.listed = map[string]*client.RoomRow{}, rl.Listed
	for _, r := range rl.Rooms {
		s.rows[r.ID] = &r
	}
	s.sent = rl
}

func (s *sideSim) put(r client.Room) {
	if s.rows == nil {
		s.rows = map[string]*client.RoomRow{}
	}
	row := &client.RoomRow{Room: r}
	if o := s.rows[r.ID]; o != nil {
		row.Ready, row.Failed, row.Changed = o.Ready, o.Failed, o.Changed
	}
	s.rows[r.ID] = row
}

func (s *sideSim) untrackAll() {
	for _, r := range s.rows {
		r.Tracked = false
	}
}

func (s *sideSim) newAccount() {
	for _, r := range s.rows {
		r.Ready, r.Changed = r.Failed, false
	}
}

// apply is what ev changes of the rooms.
func (s *sideSim) apply(ev any) {
	switch ev := ev.(type) {
	case client.StateChanged:
		s.live = ev.State == client.Live
		switch ev.State {
		case client.Live:
			if !s.listed {
				s.untrackAll()
			}
		case client.Listing:
		case client.SignedOut:
			s.listed, s.rows = false, nil
		default:
			s.listed = false
		}
	case client.ServerChanged:
		s.hasRooms = ev.Server.HasCapability("rooms")
		if !ev.Server.HasCapability("history") {
			s.untrackAll()
		}
	case client.SignedIn:
		if ev.Previous != "" && ev.Previous != ev.You.UserID {
			s.newAccount()
		}
	case client.IdentityChanged:
		if !ev.SameAccount {
			s.newAccount()
		}
	case client.RoomsListed:
		if ev.Partial {
			for _, r := range ev.Joined {
				if s.rows[r.ID] == nil {
					s.put(r)
				}
			}
			return
		}
		old := s.rows
		s.rows, s.listed = map[string]*client.RoomRow{}, true
		for _, r := range ev.Joined {
			row := &client.RoomRow{Room: r}
			if o := old[r.ID]; o != nil {
				row.Ready, row.Failed, row.Changed = o.Ready, o.Failed, o.Changed
			}
			s.rows[r.ID] = row
		}
	case roomsUpdated:
		for _, r := range slices.Concat(ev.Joined, ev.Updated) {
			if s.rows[r.ID] == nil && !slices.Contains(ev.Joined, r) {
				continue
			}
			s.put(r)
		}
		for _, id := range ev.Left {
			delete(s.rows, id)
		}
	case client.RoomRecovered:
		if r := s.rows[ev.RoomID]; r != nil {
			r.Ready, r.Failed = true, false
		}
	case client.RoomRecovery:
		if r := s.rows[ev.RoomID]; r != nil && ev.Phase == client.PhaseFailed {
			r.Ready, r.Failed = true, true
		}
	case client.MessageApplied:
		id := ev.Message.RoomID
		learns := !s.hasRooms || (s.live && !s.listed)
		if learns && ev.Change != client.ChangeNotice && proto.ValidOpaqueID(id) && s.rows[id] == nil {
			s.put(client.Room{ID: id, Title: ev.RoomTitle})
		}
	case threadChanged:
		if r := s.rows[ev.RoomID]; r != nil {
			r.Changed = ev.Changed
		}
	}
}

// before applies ev, and returns the RoomList the session sends before
// it, if any.
func (s *sideSim) before(ev any) (client.RoomList, bool) {
	s.apply(ev)
	now := client.RoomList{Listed: s.listed, Rooms: []client.RoomRow{}}
	for _, r := range s.rows {
		now.Rooms = append(now.Rooms, *r)
	}
	slices.SortFunc(now.Rooms, func(a, b client.RoomRow) int { return strings.Compare(a.ID, b.ID) })
	if now.Listed == s.sent.Listed && slices.Equal(now.Rooms, s.sent.Rooms) {
		return client.RoomList{}, false
	}
	s.sent = now
	return now, true
}
