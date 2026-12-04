package client

import (
	"encoding/json/jsontext"

	"github.com/laraande/apron-tui/internal/proto"
)

// liveKinds are the embed kinds whose snapshots change without an edit
// (§4.8.4, §4.8.5, §4.8.6).
var liveKinds = map[string]bool{"upload": true, "append": true, "terminal": true}

// classify says what an applied snapshot means for a reader. prev is the
// raw winning snapshot before it, nil when none was known.
//
// N7: "(edited)" when log_id != message_id, except (a) a snapshot with
// prev_room_id whose body is unchanged from the known one, or that has no
// known predecessor, is a move; (b) a message with an upload, append, or
// terminal embed, now or in the snapshot before, is updated, not edited.
func classify(m *proto.Message, prev jsontext.Value) Change {
	switch {
	case m.Transient():
		return ChangeNotice
	case isTrue(m.Deleted):
		return ChangeDeleted
	case m.LogID == m.MessageID:
		return ChangeNew
	}
	var pm *proto.Message
	if prev != nil {
		var p proto.Message
		if proto.Unmarshal(prev, &p) == nil {
			pm = &p
		}
	}
	if m.PrevRoomID != "" && (pm == nil || sameBody(pm.Body, m.Body)) {
		return ChangeMoved
	}
	if hasLiveEmbed(m) || (pm != nil && hasLiveEmbed(pm)) {
		return ChangeUpdated
	}
	return ChangeEdited
}

func isTrue(o proto.Opt[bool]) bool { v, ok := o.Get(); return ok && v }

func hasLiveEmbed(m *proto.Message) bool {
	if m.Body == nil {
		return false
	}
	embeds, _ := m.Body.Embeds.Get()
	for _, e := range embeds {
		var k struct {
			Kind string `json:"kind"`
		}
		if proto.Unmarshal(e, &k) == nil && liveKinds[k.Kind] {
			return true
		}
	}
	return false
}

// sameBody compares text and format only, as N7 says: a change of embeds or
// mentions alone is not shown as "(edited)".
func sameBody(a, b *proto.Body) bool {
	if a == nil || b == nil {
		return a == b
	}
	at, _ := a.Text.Get()
	bt, _ := b.Text.Get()
	af, _ := a.Format.Get()
	bf, _ := b.Format.Get()
	return at == bt && af == bf
}

// Edited reports whether the pane marks a snapshot "(edited)" (design
// §8.5). The pane holds the winning snapshot only, so it is classify
// without a predecessor (N7): a later snapshot that is not a tombstone, a
// move, or a message with a live embed.
func Edited(m proto.Message) bool { return classify(&m, nil) == ChangeEdited }
