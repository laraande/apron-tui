package store

import (
	"cmp"
	"encoding/json/jsontext"
	"errors"
	"slices"

	"github.com/laraande/apron-tui/internal/proto"
)

// PageError says why a history page is invalid (docs/DESIGN.md §6.5). An
// invalid page fails the room's recovery.
type PageError struct{ Reason string }

func (e *PageError) Error() string { return "store: invalid history page: " + e.Reason }

func invalid(reason string) error { return &PageError{reason} }

// Page is a validated history page: its bounds and its effective lower bound,
// as numbers.
type Page struct {
	First, Last LogID // the slice before compaction (§4.3.2); both 0 for an empty slice
	More        bool
	Latest      LogID
	Bound       LogID // effective lower bound (§4.3.3)
}

// ValidatePage checks a history result against the request that asked for
// it (docs/DESIGN.md §6.5, N24). The rules depend on the direction: a
// request with After pages forward, one without pages backward (§4.3.2).
func ValidatePage(res *proto.HistoryResult, req proto.History) (Page, error) {
	var p Page
	more, ok := res.More.Get()
	if !ok {
		return p, invalid("more is not a boolean")
	}
	p.More = more
	latest, ok := res.LatestLogID.Get()
	if !ok {
		return p, invalid("latest_log_id missing")
	}
	var err error
	if p.Latest, err = proto.ParseLogID(latest); err != nil {
		return p, invalid("latest_log_id invalid")
	}
	if !res.HistoryLogID.Set {
		return p, invalid("history_log_id missing")
	}
	if res.HistoryLogID.Null {
		p.Bound = p.Latest + 1 // §4.3.3
	} else if p.Bound, err = proto.ParseLogID(res.HistoryLogID.V); err != nil {
		return p, invalid("history_log_id invalid")
	}
	if res.Rooms.Null || res.Messages.Null || res.Reactions.Null || res.Memberships.Null {
		return p, invalid("a record array is not an array")
	}
	first, hasFirst := res.FirstLogID.Get()
	last, hasLast := res.LastLogID.Get()
	if hasFirst != hasLast || res.FirstLogID.Null || res.LastLogID.Null {
		return p, invalid("first_log_id and last_log_id must come together") // §4.3.2
	}
	if hasFirst {
		var e1, e2 error
		p.First, e1 = proto.ParseLogID(first)
		p.Last, e2 = proto.ParseLogID(last)
		if e1 != nil || e2 != nil {
			return p, invalid("slice bound invalid")
		}
		if p.First > p.Last {
			return p, invalid("first_log_id > last_log_id")
		}
	} else if more {
		return p, invalid("more without bounds")
	}
	after, before, err := reqBounds(req)
	if err != nil {
		return p, err
	}
	if req.After != "" {
		// Forward (N24): the profile's rule, with the request's own before
		// in place of H. A one-record page with last_log_id == after is valid.
		if more && (p.Last < after || before != 0 && p.Last >= before) {
			return p, invalid("forward page does not advance within its bounds")
		}
	} else if hasFirst && before != 0 && p.Last > before {
		// Backward (N24): only a slice past the requested before is wrong.
		// more: true with last_log_id == before is the normal newest page.
		return p, invalid("backward page ends past before")
	}
	return p, nil
}

// ErrBadRequest is returned for a request whose after or before is not a
// valid log_id: a bug in the caller, not an invalid page.
var ErrBadRequest = errors.New("store: history request has an invalid bound")

func reqBounds(req proto.History) (after, before LogID, err error) {
	if req.After != "" {
		if after, err = proto.ParseLogID(req.After); err != nil {
			return 0, 0, ErrBadRequest
		}
	}
	if req.Before != "" {
		if before, err = proto.ParseLogID(req.Before); err != nil {
			return 0, 0, ErrBadRequest
		}
	}
	return after, before, nil
}

// ApplyHistory validates a page for a room's request and applies it: the
// floor first, then every record of the four arrays. Records are not
// filtered by the requested room (§4.3.1: a move snapshot in room A's log
// carries room_id B). Message and reaction records below the floor are
// ignored, memberships are not (wire README "History recovery profile").
// Room records' delivery fields are ignored (§4.3.3).
//
// Without room_id the page's bound is the server log's (§4.3.3): it raises
// the floor of every room. grew reports whether a floor rose; FloorsRaised
// says which, and the caller then trims (docs/DESIGN.md §6.4 step 6). On an
// invalid page nothing is applied.
func (s *Store) ApplyHistory(res *proto.HistoryResult, req proto.History) (p Page, grew bool, err error) {
	return s.ApplyHistoryWith(res, req, nil)
}

// ApplyHistoryWith is ApplyHistory, with each element of the page's
// messages passed to msg instead of ApplyMessage, in ascending log_id
// order, so that the session applies it there and reports what it changed, as for
// a live message. msg must apply it with ApplyMessage. nil: ApplyMessage.
func (s *Store) ApplyHistoryWith(res *proto.HistoryResult, req proto.History, msg func(jsontext.Value)) (p Page, grew bool, err error) {
	if p, err = ValidatePage(res, req); err != nil {
		return p, false, err
	}
	if req.RoomID != "" {
		r := s.room(req.RoomID)
		grew = s.raiseFloor(req.RoomID, r, p.Bound)
		r.seeLog(p.Latest)
	} else if p.Bound > s.serverFloor {
		s.serverFloor = p.Bound
		for id, r := range s.rooms {
			grew = s.raiseFloor(id, r, p.Bound) || grew
		}
	}
	s.applyRecords(res, msg)
	return p, grew, nil
}

// applyRecords applies every record of a page; the order across the arrays
// does not matter (§4.3.5). Messages go in ascending log_id order, so that
// a caller that reports them reports them in the order they happened; the
// replay rule makes the order harmless (§2.3).
func (s *Store) applyRecords(res *proto.HistoryResult, msg func(jsontext.Value)) {
	for _, raw := range res.Rooms.V {
		s.ApplyRoom(raw, FromHistory)
	}
	if msg == nil {
		msg = func(raw jsontext.Value) { s.ApplyMessage(raw) }
	}
	for _, raw := range byLogID(res.Messages.V) {
		msg(raw)
	}
	for _, raw := range res.Reactions.V {
		s.ApplyReactions(raw)
	}
	for _, raw := range res.Memberships.V {
		s.ApplyMembership(raw)
	}
}

// byLogID returns the records sorted by log_id, stably; a record without a
// valid log_id sorts first (the store drops it).
func byLogID(recs []jsontext.Value) []jsontext.Value {
	type keyed struct {
		lg  LogID
		raw jsontext.Value
	}
	ks := make([]keyed, len(recs))
	for i, raw := range recs {
		var h struct {
			LogID string `json:"log_id"`
		}
		// Best effort: a body of the wrong shape leaves LogID empty.
		_ = proto.Unmarshal(raw, &h)
		lg, _ := proto.ParseLogID(h.LogID)
		ks[i] = keyed{lg, raw}
	}
	slices.SortStableFunc(ks, func(a, b keyed) int { return cmp.Compare(a.lg, b.lg) })
	out := make([]jsontext.Value, len(ks))
	for i, k := range ks {
		out[i] = k.raw
	}
	return out
}
