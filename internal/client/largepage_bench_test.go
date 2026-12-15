package client

import (
	"encoding/json/jsontext"
	"fmt"
	"runtime"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// largePage is a history reply frame of PageLimit messages that is about
// size bytes in all: the largest page a read limit of size lets through
// (N13).
func largePage(size int) []byte {
	body := strings.Repeat("x", size/PageLimit-200)
	msgs := make([]string, 0, PageLimit)
	for i := 1; i <= PageLimit; i++ {
		id := strconv.Itoa(i)
		msgs = append(msgs, `{"message_id":"`+id+`","log_id":"`+id+`","room_id":"a","from":{"user_id":"u"},"body":{"text":"`+body+`"}}`)
	}
	return []byte(`{"id":"1","result":` + page("1", strconv.Itoa(PageLimit), false, strconv.Itoa(PageLimit), "1", msgs...) + `}`)
}

// applyLargePage is the work of one page on the session loop: the frame
// decoded, its result decoded and validated, and each message decoded and
// applied, as page and applyMessage do.
func applyLargePage(b []byte) (*store.Store, error) {
	f, err := proto.DecodeFrame(b)
	if err != nil {
		return nil, err
	}
	hr, err := proto.DecodeResult[proto.HistoryResult](f.Result)
	if err != nil {
		return nil, err
	}
	s := store.New(store.Config{History: true})
	req := proto.History{RoomID: "a", Before: strconv.Itoa(PageLimit + 1), Limit: PageLimit}
	_, _, err = s.ApplyHistoryWith(&hr, req, func(raw jsontext.Value) {
		var m proto.Message
		if proto.Unmarshal(raw, &m) == nil {
			s.ApplyMessage(raw)
		}
	})
	return s, err
}

// BenchmarkLargePage measures a page at a read limit of 1, 8 and 16 MiB
// (N13, the M2 design review's decision 5: the limit is measured on the
// Pi). Besides time and allocations per page it reports peak-heap-MiB, the
// most heap in use while pages were applied, sampled every millisecond.
// It includes the frame itself, which stands for the WebSocket read
// buffer, and garbage of earlier iterations not yet collected: an upper
// bound. Sampling uses runtime/metrics, which does not stop the world. On the Pi:
//
//	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c -o largepage.test ./internal/client
//	./largepage.test -test.run '^$' -test.bench LargePage -test.benchmem -test.count 3
func BenchmarkLargePage(b *testing.B) {
	for _, mib := range []int{1, 8, 16} {
		frame := largePage(mib << 20)
		b.Run(fmt.Sprintf("%dMiB", mib), func(b *testing.B) {
			b.SetBytes(int64(len(frame)))
			runtime.GC()
			var peak atomic.Uint64
			stop := make(chan struct{})
			done := make(chan struct{})
			go func() {
				defer close(done)
				sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
				t := time.NewTicker(time.Millisecond)
				defer t.Stop()
				for {
					metrics.Read(sample)
					if v := sample[0].Value.Uint64(); v > peak.Load() {
						peak.Store(v)
					}
					select {
					case <-stop:
						return
					case <-t.C:
					}
				}
			}()
			for b.Loop() {
				if _, err := applyLargePage(frame); err != nil {
					b.Fatal(err)
				}
			}
			close(stop)
			<-done
			b.ReportMetric(float64(peak.Load())/(1<<20), "peak-heap-MiB")
		})
	}
}

// TestLargePageApplies keeps the benchmark's page valid: every message of
// a page at the read limit applies.
func TestLargePageApplies(t *testing.T) {
	frame := largePage(ReadLimit)
	if len(frame) > ReadLimit {
		t.Fatalf("frame %d bytes, above ReadLimit", len(frame))
	}
	s, err := applyLargePage(frame)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(s.Homed("a")); n != PageLimit {
		t.Errorf("%d messages applied, want %d", n, PageLimit)
	}
}
