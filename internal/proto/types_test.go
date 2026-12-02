package proto

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"reflect"
	"strings"
	"testing"
)

func TestOpt(t *testing.T) {
	var u User
	if err := json.Unmarshal([]byte(`{"user_id":"a","name":"","avatar":null}`), &u); err != nil {
		t.Fatal(err)
	}
	// §3.3.1: absent keeps, an empty value clears, null is an ordinary value.
	if v, ok := u.Name.Get(); !ok || v != "" || !u.Name.Set || u.Name.Null {
		t.Errorf("name = %+v, want present and empty", u.Name)
	}
	if _, ok := u.Avatar.Get(); ok || !u.Avatar.Set || !u.Avatar.Null {
		t.Errorf("avatar = %+v, want present and null", u.Avatar)
	}
	if u.Roles.Set || !u.Roles.IsZero() {
		t.Errorf("roles = %+v, want absent", u.Roles)
	}
	b, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"user_id":"a","name":"","avatar":null}` {
		t.Errorf("round trip = %s", b)
	}
	if err := json.Unmarshal([]byte(`{"user_id":"a","name":5}`), &u); err == nil {
		t.Error("number accepted as name")
	}
}

// A save keeps body members this client does not know (wire README, "What a
// conforming client sends": body keeps any other body keys), and every
// present field stays present, null included (§2.3).
func TestBodyRoundTrip(t *testing.T) {
	in := `{"text":"hi","format":"markdown","mentions":[],"embeds":[{"kind":"x","og":null}],"color":"red","z":{"a":[1,null]}}`
	var b Body
	if err := json.Unmarshal([]byte(in), &b); err != nil {
		t.Fatal(err)
	}
	if v, _ := b.Text.Get(); v != "hi" {
		t.Errorf("text = %q", v)
	}
	if m, ok := b.Mentions.Get(); !ok || m == nil || len(m) != 0 {
		t.Errorf("mentions = %+v, want present and empty", b.Mentions)
	}
	out, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	assertSameJSON(t, out, []byte(in))

	b = Body{}
	if err := json.Unmarshal([]byte(`{"embeds":[{"kind":"upload"}]}`), &b); err != nil {
		t.Fatal(err)
	}
	if b.Text.Set || b.Format.Set {
		t.Error("absent text/format must stay absent (no defaults materialized)")
	}
}

func assertSameJSON(t *testing.T, got, want []byte) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestMessage(t *testing.T) {
	var m Message
	in := `{"message_id":"101","log_id":"105","room_id":"r","from":{"user_id":"a","name":"A"},
		"body":{"text":"x"},"reply_to":{"message_id":"100","log_id":"100","room_id":"s","from":{"user_id":"b"},"body":{"text":"y"},"reply_to":{"message_id":"99"}},
		"prev_log_id":"101","prev_room_id":"s","deleted":false,"ext":{"k":null},"unknown":1}`
	if err := json.Unmarshal([]byte(in), &m); err != nil {
		t.Fatal(err)
	}
	if m.Transient() || m.ReplyTo.ReplyTo.MessageID != "99" || m.ReplyTo.ReplyTo.LogID != "" {
		t.Errorf("got %+v", m)
	}
	if d, ok := m.Deleted.Get(); !ok || d {
		t.Errorf("deleted = %+v, want present false", m.Deleted)
	}
	if string(m.Ext) != `{"k":null}` {
		t.Errorf("ext = %s, want kept exactly", m.Ext)
	}
	// Tombstone: no body (§4.4).
	m = Message{}
	if err := json.Unmarshal([]byte(`{"message_id":"1","log_id":"2","room_id":"r","from":{"user_id":"a"},"deleted":true}`), &m); err != nil {
		t.Fatal(err)
	}
	if m.Body != nil || !m.Deleted.V {
		t.Errorf("tombstone = %+v", m)
	}
	// Transient notice: no message_id (§3.5.3).
	m = Message{}
	if err := json.Unmarshal([]byte(`{"from":{"user_id":"~private"},"body":{"text":"welcome"}}`), &m); err != nil {
		t.Fatal(err)
	}
	if !m.Transient() {
		t.Error("message without message_id is transient")
	}
	// IDs are strings (§2): a number is not a message_id.
	if err := json.Unmarshal([]byte(`{"message_id":101}`), &m); err == nil {
		t.Error("numeric message_id accepted")
	}
}

func TestServer(t *testing.T) {
	var s Server
	if err := json.Unmarshal([]byte(`{"apron":11,"auth":["token"],"capabilities":["history","edit"],"ping":20.5,"labels":{"token":"Invite code"}}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.Apron != 11 {
		t.Errorf("apron = %v", s.Apron)
	}
	if !s.HasCapability("edit") || s.HasCapability("rooms") || s.HasCapability("") {
		t.Error("HasCapability")
	}
	if got := s.SignupSchemes(); !reflect.DeepEqual(got, []string{"token"}) {
		t.Errorf("absent signup = %v, want auth", got)
	}
	s.Signup = Some([]string{"guest"})
	if got := s.SignupSchemes(); !reflect.DeepEqual(got, []string{"guest"}) {
		t.Errorf("signup = %v", got)
	}
	s.Signup = Some([]string{})
	if got := s.SignupSchemes(); len(got) != 0 {
		t.Errorf("empty signup = %v, want none", got)
	}
	if l, ok := s.Label("token"); s.Ping != 20.5 || !ok || l != "Invite code" {
		t.Errorf("got %+v", s)
	}
	// A label that is not a string is ignored, not fatal to the frame.
	s = Server{}
	if err := json.Unmarshal([]byte(`{"apron":11,"auth":["guest"],"labels":{"guest":{"en":"Guest"},"token":5}}`), &s); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Label("guest"); ok {
		t.Error("object label read as a string")
	}
	if _, ok := s.Label("external"); ok {
		t.Error("absent label found")
	}
}

func TestUserNoticeRemoval(t *testing.T) {
	n, err := DecodeParams[UserNotice](Frame{Method: MethodUser, Params: jsontext.Value(`{"new":{},"old":{"user_id":"guest_1234"}}`)})
	if err != nil {
		t.Fatal(err)
	}
	if n.New == nil || n.New.UserID != "" || n.Old.UserID != "guest_1234" || n.You != nil {
		t.Errorf("got %+v", n)
	}
}

func TestDecodeParams(t *testing.T) {
	// Absent params decode as {}.
	if _, err := DecodeParams[UserNotice](Frame{Method: "user"}); err != nil {
		t.Error(err)
	}
	// A decode error names no server text: not the method, not the value.
	_, err := DecodeParams[Message](Frame{Method: "message\x1b[31m", Params: jsontext.Value(`{"room_id":["\u001b]52;c;x\u0007"]}`)})
	if err == nil {
		t.Fatal("array room_id accepted")
	}
	if strings.ContainsAny(err.Error(), "\x1b\x07") || strings.Contains(err.Error(), "room_id") {
		t.Errorf("error leaks server text: %q", err)
	}
	if _, err := DecodeResult[MessageResult](jsontext.Value(`{"message_id":"1"}`)); err != nil {
		t.Error(err)
	}
}
