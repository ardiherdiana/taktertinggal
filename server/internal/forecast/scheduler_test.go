package forecast

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"taktertinggal/server/internal/bmkg"
)

type fakeFetcher struct {
	mu    sync.Mutex
	calls []string
	fail  map[string]error
	// block membuat Fetch menunggu sampai ctx selesai.
	block bool
}

func (f *fakeFetcher) Fetch(ctx context.Context, adm4 string) (bmkg.Forecast, []byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, adm4)
	f.mu.Unlock()
	if f.block {
		<-ctx.Done()
		return bmkg.Forecast{}, nil, ctx.Err()
	}
	if err := f.fail[adm4]; err != nil {
		return bmkg.Forecast{}, nil, err
	}
	fc := bmkg.Forecast{Adm4: adm4, Slots: []bmkg.Slot{{Time: time.Unix(0, 0).UTC(), WeatherCode: 3, WeatherDesc: "Berawan"}}}
	return fc, []byte(`{}`), nil
}

func (f *fakeFetcher) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type fakeCache struct {
	mu        sync.Mutex
	targets   []Target
	targetErr error
	success   []string
	failures  []string
	prunes    int
}

func (c *fakeCache) Targets(context.Context) ([]Target, error) { return c.targets, c.targetErr }

func (c *fakeCache) SaveSuccess(_ context.Context, t Target, _ []byte, _ bmkg.Forecast, _ time.Time) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.success = append(c.success, t.Adm4)
	return int64(len(c.success)), nil
}

func (c *fakeCache) SaveFailure(_ context.Context, t Target, _ time.Time, _ error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.failures = append(c.failures, t.Adm4)
	return nil
}

func (c *fakeCache) Prune(context.Context, time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.prunes++
	return nil
}

var twoTargets = []Target{
	{RegionID: 1, Adm4: "31.75.03.1001", Name: "Kampung Melayu"},
	{RegionID: 2, Adm4: "31.75.03.1002", Name: "Bidara Cina"},
}

func TestRunOnceIsolatesFailures(t *testing.T) {
	f := &fakeFetcher{fail: map[string]error{"31.75.03.1001": &bmkg.StatusError{Code: 503}}}
	c := &fakeCache{targets: twoTargets}
	s := &Scheduler{Fetcher: f, Cache: c}

	res := s.RunOnce(context.Background())
	if res != (Result{Targets: 2, OK: 1, Failed: 1}) {
		t.Errorf("hasil = %+v", res)
	}
	if len(c.failures) != 1 || c.failures[0] != "31.75.03.1001" {
		t.Errorf("kegagalan tercatat = %v", c.failures)
	}
	if len(c.success) != 1 || c.success[0] != "31.75.03.1002" {
		t.Errorf("sukses tercatat = %v", c.success)
	}
	if c.prunes != 1 {
		t.Errorf("Prune dipanggil %d kali, ingin 1", c.prunes)
	}
}

func TestRunOnceTargetsError(t *testing.T) {
	c := &fakeCache{targetErr: errors.New("db mati")}
	res := (&Scheduler{Fetcher: &fakeFetcher{}, Cache: c}).RunOnce(context.Background())
	if res.Failed != 1 || res.Targets != 0 {
		t.Errorf("hasil = %+v", res)
	}
}

func TestRunOnceRespectsGap(t *testing.T) {
	f := &fakeFetcher{}
	c := &fakeCache{targets: append(append([]Target{}, twoTargets...), Target{RegionID: 3, Adm4: "31.75.03.1003"})}
	s := &Scheduler{Fetcher: f, Cache: c, RequestGap: 40 * time.Millisecond}

	start := time.Now()
	s.RunOnce(context.Background())
	if d := time.Since(start); d < 80*time.Millisecond {
		t.Errorf("3 permintaan selesai dalam %v, ingin minimal 2 jeda (80ms)", d)
	}
}

func TestRunStopsOnCancel(t *testing.T) {
	f := &fakeFetcher{}
	c := &fakeCache{targets: twoTargets}
	s := &Scheduler{Fetcher: f, Cache: c, Interval: time.Hour}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.Run(ctx)
		close(done)
	}()

	// Putaran pertama langsung jalan saat start.
	deadline := time.Now().Add(2 * time.Second)
	for f.callCount() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if f.callCount() != 2 {
		t.Fatalf("putaran pertama memanggil BMKG %d kali, ingin 2", f.callCount())
	}

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run tidak berhenti setelah ctx dibatalkan")
	}
}

func TestRunCancelDuringFetchIsNotFailure(t *testing.T) {
	f := &fakeFetcher{block: true}
	c := &fakeCache{targets: twoTargets}
	s := &Scheduler{Fetcher: f, Cache: c, Interval: time.Hour}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.Run(ctx)
		close(done)
	}()
	for f.callCount() < 1 {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run tidak berhenti saat Fetch sedang berjalan")
	}
	if len(c.failures) != 0 {
		t.Errorf("pembatalan saat berhenti tercatat sebagai kegagalan: %v", c.failures)
	}
	if f.callCount() != 1 {
		t.Errorf("Fetch dipanggil %d kali setelah berhenti, ingin 1", f.callCount())
	}
}

func TestRunRetriesSoonerAfterFailure(t *testing.T) {
	f := &fakeFetcher{fail: map[string]error{"31.75.03.1001": errors.New("timeout")}}
	c := &fakeCache{targets: twoTargets[:1]}
	s := &Scheduler{Fetcher: f, Cache: c, Interval: time.Hour, RetryDelay: 20 * time.Millisecond}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)

	deadline := time.Now().Add(2 * time.Second)
	for f.callCount() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if f.callCount() < 3 {
		t.Errorf("setelah gagal, BMKG hanya dicoba %d kali; ingin dicoba ulang tiap RetryDelay", f.callCount())
	}
}
