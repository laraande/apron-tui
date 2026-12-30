package proto

import (
	"errors"
	"slices"
	"testing"

	"encoding/json/jsontext"
)

func limits(caps []string, ext string) UploadLimits {
	s := Server{Capabilities: caps, Ext: jsontext.Value(ext)}
	return s.UploadLimits()
}

func upload(patterns string) UploadLimits {
	return limits([]string{"ext:media"}, `{"media":{"upload":`+patterns+`}}`)
}

type limitCase struct {
	contentType string
	size        int64
	want        error
}

func checkLimits(t *testing.T, name string, l UploadLimits, cases ...limitCase) {
	t.Helper()
	for _, c := range cases {
		if err := l.Check(c.contentType, c.size); !errors.Is(err, c.want) {
			t.Errorf("%s: %q of %d: %v, want %v", name, c.contentType, c.size, err, c.want)
		}
	}
}

// N106 (M4.2a1, B8): the most specific pattern that matches the type
// decides, alone.
func TestN106_UploadLimits(t *testing.T) {
	l := upload(`{"image/png":{"max_bytes":10},"IMAGE/*":{"max_bytes":100},"*/*":{"max_bytes":1000}}`)
	checkLimits(t, "three patterns", l,
		limitCase{"image/png", 10, nil},
		limitCase{"image/png", 11, ErrUploadTooLarge},
		limitCase{"Image/PNG", 11, ErrUploadTooLarge},
		limitCase{"image/gif", 100, nil},
		limitCase{"image/gif", 101, ErrUploadTooLarge},
		limitCase{"text/plain", 1000, nil},
		limitCase{"text/plain", 1001, ErrUploadTooLarge},
	)
	checkLimits(t, "the type alone decides", upload(`{"image/png":{"max_bytes":100},"image/*":{"max_bytes":10}}`),
		limitCase{"image/png", 100, nil},
	)
	// The spec's example.
	checkLimits(t, "no match", upload(`{"image/*":{"max_bytes":5242880,"max_side":2048},"audio/*":{"max_bytes":10485760}}`),
		limitCase{"image/jpeg", 5242880, nil},
		limitCase{"image/jpeg", 5242881, ErrUploadTooLarge},
		limitCase{"audio/ogg", 10485760, nil},
		limitCase{"application/pdf", 0, ErrUploadType},
	)
	var large *UploadTooLargeError
	if err := l.Check("image/png", 11); !errors.As(err, &large) || large.Max != 10 {
		t.Errorf("%v: the limit that decides", err)
	}
	example := `{"media":{"upload":{"image/*":{"max_bytes":1}}}}`
	for _, tc := range []struct {
		name string
		caps []string
		ext  string
	}{
		{"no capability", nil, example},
		{"another capability", []string{"ext:settings"}, example},
		{"no ext", []string{"ext:media"}, ``},
		{"no media", []string{"ext:media"}, `{}`},
		{"no upload", []string{"ext:media"}, `{"media":{"origins":[]}}`},
		{"null upload", []string{"ext:media"}, `{"media":{"upload":null}}`},
		{"a list", []string{"ext:media"}, `{"media":{"upload":[]}}`},
		{"a number", []string{"ext:media"}, `{"media":{"upload":5}}`},
		{"media is a list", []string{"ext:media"}, `{"media":[]}`},
	} {
		checkLimits(t, tc.name, limits(tc.caps, tc.ext),
			limitCase{"application/pdf", 1 << 40, nil}, limitCase{"", 1 << 40, nil})
	}
}

// N105 (B9): a file of no known type is refused only by */* or an empty
// upload.
func TestN105_UploadLimitsUnknownType(t *testing.T) {
	checkLimits(t, "no */*", upload(`{"image/*":{"max_bytes":1}}`), limitCase{"", 1 << 40, nil})
	checkLimits(t, "*/*", upload(`{"image/*":{"max_bytes":1},"*/*":{"max_bytes":5}}`),
		limitCase{"", 5, nil}, limitCase{"", 6, ErrUploadTooLarge})
	checkLimits(t, "empty", upload(`{}`),
		limitCase{"", 0, ErrUploadType}, limitCase{"image/png", 0, ErrUploadType})
}

// N106 (B10): malformed patterns and limits.
func TestN106_UploadLimitsMalformed(t *testing.T) {
	for _, only := range []string{
		`{"image":{"max_bytes":1}}`, `{"*/png":{"max_bytes":1}}`, `{"image/p*":{"max_bytes":1}}`,
		`{"":{}}`, `{"a/b/c":{}}`, `{"image/":{}}`, `{"/png":{}}`, `{"image /png":{}}`,
	} {
		checkLimits(t, only, upload(only), limitCase{"image/png", 1 << 40, nil}, limitCase{"text/plain", 1 << 40, nil})
	}
	for _, v := range []string{
		`null`, `5`, `[]`, `"x"`, `{}`, `{"max_bytes":null}`, `{"max_bytes":"1"}`,
		`{"max_bytes":-1}`, `{"max_bytes":1e400}`, `{"max_bytes":true}`, `{"max_side":1}`,
	} {
		l := upload(`{"image/png":` + v + `}`)
		checkLimits(t, v, l, limitCase{"image/png", 1 << 40, nil}, limitCase{"text/plain", 0, ErrUploadType})
	}
	checkLimits(t, "0", upload(`{"*/*":{"max_bytes":0}}`), limitCase{"a/b", 0, nil}, limitCase{"a/b", 1, ErrUploadTooLarge})
	checkLimits(t, "a fraction", upload(`{"*/*":{"max_bytes":1.5e1}}`), limitCase{"a/b", 15, nil}, limitCase{"a/b", 16, ErrUploadTooLarge})
	checkLimits(t, "case", upload(`{"image/png":{"max_bytes":9},"IMAGE/PNG":{"max_bytes":5},"Image/Png":{}}`),
		limitCase{"image/png", 5, nil}, limitCase{"image/png", 6, ErrUploadTooLarge})
}

// B11: a result's embeds, in order (the spec's example, §4.8.3), and
// malformed ones that keep the message_id.
func TestMessageResultEmbeds(t *testing.T) {
	for _, tc := range []struct {
		name, result string
		want         WriteEmbeds
	}{
		{"the spec's", `{"message_id":"1724803500000","embeds":[{"embed_id":"embed_1235","kind":"upload","write_url":"https://chat.example/w/4c7a"}]}`,
			WriteEmbeds{{"embed_1235", "upload", "https://chat.example/w/4c7a"}}},
		{"in order", `{"message_id":"1724803500000","embeds":[{"embed_id":"b"},{"embed_id":"a"}]}`, WriteEmbeds{{ID: "b"}, {ID: "a"}}},
		{"none", `{"message_id":"1724803500000"}`, nil},
		{"null", `{"message_id":"1724803500000","embeds":null}`, nil},
		{"an object", `{"message_id":"1724803500000","embeds":{}}`, nil},
		{"a string", `{"message_id":"1724803500000","embeds":"x"}`, nil},
		{"entries that are no object", `{"message_id":"1724803500000","embeds":[1,null,"x",[]]}`, WriteEmbeds{{}, {}, {}, {}}},
		{"members of other shapes", `{"message_id":"1724803500000","embeds":[{"embed_id":5,"kind":"upload","write_url":{}}]}`,
			WriteEmbeds{{Kind: "upload"}}},
	} {
		got, err := DecodeResult[MessageResult](jsontext.Value(tc.result))
		if err != nil || got.MessageID != "1724803500000" || !slices.Equal(got.Embeds, tc.want) {
			t.Errorf("%s: %+v, %v; want %+v", tc.name, got, err, tc.want)
		}
	}
}

// C28: no ext value and no result panics.
func FuzzUploadLimitsAndResult(f *testing.F) {
	for _, s := range []string{
		`{"media":{"upload":{"image/*":{"max_bytes":5,"max_side":2}}}}`, `{"media":{"upload":{}}}`,
		`{"media":{"upload":{"*/*":{"max_bytes":1e999}}}}`, `{"message_id":"1","embeds":[{"write_url":"u"},1]}`,
		`{"embeds":{}}`, `null`, `{`, `{"media":{"upload":{"\ud800/*":{}}}}`,
	} {
		f.Add([]byte(s), "image/png", int64(6))
	}
	f.Fuzz(func(t *testing.T, raw []byte, contentType string, size int64) {
		l := limits([]string{"ext:media"}, string(raw))
		err := l.Check(contentType, size)
		if err != nil && !errors.Is(err, ErrUploadType) && !errors.Is(err, ErrUploadTooLarge) {
			t.Fatal(err)
		}
		res, err := DecodeResult[MessageResult](jsontext.Value(raw))
		if err == nil && len(res.Embeds) > len(raw) {
			t.Fatalf("more embeds than bytes in %q", raw)
		}
	})
}
