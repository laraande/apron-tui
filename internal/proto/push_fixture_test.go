package proto

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"testing"
)

// TestServerFramePushShapesDecode: apron-tui does not use push (DESIGN
// §1), so a server frame decodes whatever its push holds: every server
// frame of the spec's push fixture, valid or not (§4.9; a push
// configuration we never read cannot make the frame unusable, §1), and the
// v10 shape that servers still send for older clients (`wake`, `key`).
func TestServerFramePushShapesDecode(t *testing.T) {
	b, err := os.ReadFile("../../protocol/tests/fixtures/push.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Servers []struct {
			Name  string         `json:"name"`
			Frame jsontext.Value `json:"frame"`
		} `json:"servers"`
	}
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Servers) == 0 {
		t.Fatal("push.json has no server frames")
	}
	type frame struct {
		name string
		raw  jsontext.Value
	}
	frames := []frame{
		{"inline/v10-compat", jsontext.Value(`{"method":"server","params":{"apron":11,"auth":["token"],` +
			`"push":{"wake":["mentions","badge"],"webpush":{"key":"BNcR","vapid_key":"BNcR","triggers":["mentions"]}}}}`)},
		{"inline/v10", jsontext.Value(`{"method":"server","params":{"apron":10,"auth":["token"],"push":{"wake":["mentions"],"webpush":{"key":"BNcR"}}}}`)},
	}
	for _, s := range fx.Servers {
		frames = append(frames, frame{"push.json/" + s.Name, s.Frame})
	}
	for _, fr := range frames {
		name, raw := fr.name, fr.raw
		t.Run(name, func(t *testing.T) {
			f, err := DecodeFrame(raw)
			if err != nil {
				t.Fatalf("DecodeFrame: %v", err)
			}
			srv, err := DecodeParams[Server](f)
			if err != nil {
				t.Fatalf("DecodeParams: %v", err)
			}
			if srv.Apron != 10 && srv.Apron != 11 || len(srv.Auth) == 0 || len(srv.Push) == 0 {
				t.Errorf("decoded %+v", srv)
			}
		})
	}
}
