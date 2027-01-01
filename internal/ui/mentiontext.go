package ui

import (
	"strings"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Mentions in message text (slice M3.3a3, docs/briefs/M3.3a3.md,
// docs/DESIGN.md §4.3 "In message text"): what the pane gives render for
// a message's mentions, from its body.mentions alone, the people index and
// you. Names and IDs are server bytes; they reach the screen through
// sanitize and render only.

// mentionDeps is what a body's mentions depend on besides its snapshot:
// the people index as published (a name, a look-alike, a person), who you
// are, and who the pane's authors are told apart from (B7). It is set only
// for a text textHasAt passes (an `@`, or in markdown an `&`), so a new
// index draws no other body again.
type mentionDeps struct {
	idx *client.PeopleIndex
	you string
	own int // paneData.ownGen
}

// textHasAt reports a text that may hold a mention, a look-alike token or
// a role: one with an `@`, or in markdown one with an `&`, which a
// character reference turns into an `@` as drawn (`&#64;aIice`).
func textHasAt(it *item) bool {
	if it.m.Body == nil {
		return false
	}
	t, md := bodyText(it.m.Body)
	return strings.Contains(t, "@") || md && strings.Contains(t, "&")
}

// peopleOfPane is the people index of p's own server.
func (m *Shell) peopleOfPane(p *paneData) *client.PeopleIndex {
	if i := p.srv; i >= 0 && i < len(m.servers) {
		return m.peopleOf(i)
	}
	return nil
}

// mentionDepsOf is the dependencies of it's body (see mentionDeps); the
// zero value for a text textHasAt passes over.
func (m *Shell) mentionDepsOf(p *paneData, it *item) mentionDeps {
	if it.row.Msg.Deleted && !it.notice || !textHasAt(it) {
		return mentionDeps{}
	}
	return mentionDeps{m.peopleOfPane(p), p.you(), p.ownGen}
}

// textMentions is what render needs of it's mentions and `#room_id`
// tokens: nil for a text that textHasAt and textHasHash pass over.
func (m *Shell) textMentions(p *paneData, it *item) *render.Mentions {
	hash := textHasHash(it)
	if !textHasAt(it) && !hash {
		return nil
	}
	idx, you := m.peopleOfPane(p), p.you()
	ids, _ := it.m.Body.Mentions.Get()
	t := &render.Mentions{
		IDs:   ids,
		Info:  func(id string) render.MentionInfo { return p.mentionInfo(idx, you, id) },
		Alike: func(id string) bool { return idx.LookAlike(id) != "" },
	}
	if hash {
		t.Room = m.roomLookup(p)
	}
	return t
}

// mentionInfo is how the mentioned user id is drawn (B3 to B5): yours, a
// look-alike (the index gives another user with its collision key, or the
// ID holds what sanitize.Ident removes), and the name that may follow.
func (p *paneData) mentionInfo(idx *client.PeopleIndex, you, id string) render.MentionInfo {
	return render.MentionInfo{
		You:   you != "" && id == you,
		Alike: idx.LookAlike(id) != "" || !sanitize.IdentUnchanged(id),
		Name:  p.mentionName(idx, id),
	}
}

// mentionName is the name drawn after a mention of id, "" for none (B5):
// the index's name, left out when nothing visible is left of it, when
// it equals the ID as shown ignoring case, when it starts with ~, @ or #,
// and when another user has its collision key, as their name or their ID,
// in the people index or among the pane's authors (S-M1: where the author
// line would say `Alice (@mallory)`, the text says `@mallory`).
func (p *paneData) mentionName(idx *client.PeopleIndex, id string) sanitize.Safe {
	name := idx.NameOf(id)
	n := sanitize.Ident(name)
	if !nameAfterID(n.String(), id) || idx.NameShared(id) || p.nameOwned(name, id) {
		return sanitize.Safe{}
	}
	return n
}

// nameAfterID reports whether name, as shown, may be drawn for id in message
// text: a user's after a mention, a room's title in place of a `#room_id`,
// where the ID is then not on screen (M3.10g; docs/DESIGN.md §4.3). It may
// not when it shows nothing, starts with ~, @ or #, or equals
// the ID as shown ignoring case. A name another one shares is the caller's
// to refuse, and so is a room's title with a # or @ inside (cleanTitle).
func nameAfterID(name, id string) bool {
	return sanitize.Visible(name) && strings.IndexAny(name, "~@#") != 0 &&
		!strings.EqualFold(name, sanitize.Ident(id).String())
}

// nameOwned reports whether an account other than id's has the collision key
// of name, shown for id, among those p tells apart (ownNames). p may be nil:
// no pane, no authors.
func (p *paneData) nameOwned(name, id string) bool {
	return p != nil && p.ownedIn(p.owners, name, id)
}

// ownedIn is nameOwned among owners, which holds accounts of p by key.
func (p *paneData) ownedIn(owners map[string]map[string]bool, name, id string) bool {
	own := p.account(id)
	for other := range owners[sanitize.NameKey(name, id)] {
		if other != own {
			return true
		}
	}
	return false
}

// bannerOwners are p's owners whose name or user_id holds a character of
// sanitize.BannerReserved, by its key as a banner shows it (slice M4.5a,
// B15); the others are in p.owners. It walks all of them, so a caller with
// many names takes it once. Only the keys of the names are kept, so one that
// a run of those characters cut short is missed here; the people index counts
// it whole, but for an author it does not hold. p may be nil.
func (p *paneData) bannerOwners() map[string]map[string]bool {
	if p == nil {
		return nil
	}
	shown := map[string]map[string]bool{}
	for key, owners := range p.owners {
		if !strings.ContainsAny(key, sanitize.BannerReserved) {
			continue
		}
		k := sanitize.Key(sanitize.IdentBanner(key).String())
		if shown[k] == nil {
			shown[k] = make(map[string]bool, len(owners))
		}
		for o := range owners {
			shown[k][o] = true
		}
	}
	return shown
}
