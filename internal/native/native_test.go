package native

import (
	"math"
	"testing"
	"time"
)

func TestNullDevice(t *testing.T) {
	d, err := Open(Config{Backend: Null, Rate: 48000, Period: 256, InChannels: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if d.Info.Rate != 48000 || d.Info.OutChannels != 2 || d.Info.InChannels != 1 {
		t.Fatalf("%+v", d.Info)
	}
	buf := make([]float32, 1024*2)
	d.Write(buf)
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	in := make([]float32, 4096)
	got := 0
	for end := time.Now().Add(500 * time.Millisecond); time.Now().Before(end); {
		if !d.Wait(200) {
			t.Fatal("no callback for 200 ms")
		}
		for d.FillOut() < 1024 {
			d.Write(buf[:512])
		}
		got += d.Read(in)
	}
	st := d.Stats()
	if st.Played < 20000 || st.Played > 30000 || got < 18000 {
		t.Fatalf("played %d captured %d", st.Played, got)
	}
	z, n := d.ClockOut()
	// frame 0 went out about half a second ago
	if n == 0 || math.Abs(Now()-z-0.5) > 0.1 {
		t.Fatalf("clock zero %.3f s ago after %d readings", Now()-z, n)
	}
}

func TestRealtimeNeverFails(t *testing.T) {
	done := make(chan string)
	go func() { NoDenormals(); done <- Realtime(PrioWorker) }()
	mode := <-done
	_, why := RealtimeState()
	t.Logf("real-time mode %q (%s)", mode, why)
	if mode == "" && why == "" {
		t.Fatal("no reason given")
	}
}

func TestReplySerial(t *testing.T) {
	var f dbusBuf
	f.field(6, "s", ":1.42")
	f.align(8)
	f.b = append(f.b, 5, 1, 'u', 0, 7, 0, 0, 0)
	if got := replySerial(f.b); got != 7 {
		t.Fatal(got)
	}
}

func TestSplitID(t *testing.T) {
	for in, want := range map[string][2]string{"pulse:a.monitor": {"pulse", "a.monitor"}, "alsa:hw:0,0": {"alsa", "hw:0,0"}, "x": {"", "x"}, "jack": {"jack", ""}} {
		if b, n := SplitID(in); b != want[0] || n != want[1] {
			t.Errorf("%s: %s %s", in, b, n)
		}
	}
}
