package server_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/alexfalkowski/go-health/v2/checker"
	"github.com/alexfalkowski/go-health/v2/internal/test"
	testchecker "github.com/alexfalkowski/go-health/v2/internal/test/checker"
	"github.com/alexfalkowski/go-health/v2/internal/test/sql"
	testsubscriber "github.com/alexfalkowski/go-health/v2/internal/test/subscriber"
	"github.com/alexfalkowski/go-health/v2/net"
	"github.com/alexfalkowski/go-health/v2/probe"
	"github.com/alexfalkowski/go-health/v2/server"
	"github.com/alexfalkowski/go-sync"
	"github.com/stretchr/testify/require"
)

const (
	timeout = 2 * time.Second
	period  = 500 * time.Millisecond
	wait    = 1 * time.Second
)

var invalidURL = string([]byte{0x7f})

func TestStartWithCanceledContextReturnsContextError(t *testing.T) {
	t.Parallel()

	s := server.NewServer()
	registration := server.NewRegistration("noop", time.Hour, checker.NewNoopChecker())
	s.Register("test", registration)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := s.Start(ctx)

	require.ErrorIs(t, err, context.Canceled)
}

func TestStartReturnsServiceStartError(t *testing.T) {
	s := server.NewServer()
	ch := testchecker.NewBlockingChecker()

	registration := server.NewRegistration("blocking", time.Hour, ch)
	s.Register("test", registration)

	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() {
		errc <- s.Start(ctx)
	}()

	testchecker.WaitForStarted(t, ch.Started)
	cancel()

	require.ErrorIs(t, <-errc, context.Canceled)
	testchecker.WaitForCanceled(t, ch.Canceled)
}

func TestStopReturnsContextError(t *testing.T) {
	s := server.NewServer()
	ch := testchecker.NewBlockingPeriodicChecker()

	registration := server.NewRegistration("blocking", time.Millisecond, ch)
	s.Register("test", registration)
	require.NoError(t, s.Start(t.Context()))
	testchecker.WaitForStarted(t, ch.PeriodicStarted)
	t.Cleanup(func() {
		close(ch.Release)
		_ = s.Stop(context.Background())
	})

	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()

	require.ErrorIs(t, s.Stop(ctx), context.DeadlineExceeded)
}

func TestOnlineChecker(t *testing.T) {
	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	r := server.NewOnlineRegistration(0, period)
	s.Register("test", r)

	_ = s.Observe("test", "livez", r.Name)
	ob, _ := s.Observer("test", "livez")

	_ = s.Start(t.Context())

	testsubscriber.RequireObserverNoError(t, ob)
}

func TestInvalidOnlineChecker(t *testing.T) {
	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	r := server.NewOnlineRegistration(0, period, checker.WithURLs(invalidURL, "https://www.assaaasss.com/"))
	s.Register("test", r)

	_ = s.Observe("test", "livez", r.Name)
	ob, _ := s.Observer("test", "livez")

	_ = s.Start(t.Context())

	testsubscriber.RequireObserverError(t, ob)
}

func TestValidHTTPChecker(t *testing.T) {
	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	checker := checker.NewHTTPChecker("https://www.google.com/", 0)
	r := server.NewRegistration("google", period, checker)
	s.Register("test", r)

	_ = s.Observe("test", "livez", r.Name)
	ob, _ := s.Observer("test", "livez")

	_ = s.Start(t.Context())

	testsubscriber.RequireObserverNoError(t, ob)
}

func TestInvalidURLHTTPChecker(t *testing.T) {
	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	checker := checker.NewHTTPChecker("https://www.assaaasss.com/", timeout)
	r := server.NewRegistration("assaaasss", period, checker)
	s.Register("test", r)

	_ = s.Observe("test", "livez", r.Name)
	ob, _ := s.Observer("test", "livez")

	_ = s.Start(t.Context())

	testsubscriber.RequireObserverError(t, ob)
}

func TestMalformedURLHTTPChecker(t *testing.T) {
	t.Parallel()

	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	checker := checker.NewHTTPChecker(invalidURL, timeout)
	r := server.NewRegistration("assaaasss", period, checker)
	s.Register("test", r)

	_ = s.Observe("test", "livez", r.Name)
	ob, _ := s.Observer("test", "livez")

	_ = s.Start(t.Context())

	testsubscriber.RequireObserverError(t, ob)
}

func TestInvalidCodeHTTPChecker(t *testing.T) {
	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	checker := checker.NewHTTPChecker(test.StatusURL("400"), timeout)
	r := server.NewRegistration("http400", period, checker)
	s.Register("test", r)

	_ = s.Observe("test", "livez", r.Name)
	ob, _ := s.Observer("test", "livez")

	_ = s.Start(t.Context())

	testsubscriber.RequireObserverError(t, ob)
}

func TestTimeoutHTTPChecker(t *testing.T) {
	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	checker := checker.NewHTTPChecker(test.StatusURL("200?sleep=5s"), timeout)
	r := server.NewRegistration("http200", period, checker)
	s.Register("test", r)

	_ = s.Observe("test", "livez", r.Name)
	ob, _ := s.Observer("test", "livez")

	_ = s.Start(t.Context())

	testsubscriber.RequireObserverError(t, ob)
}

func TestInvalidPeriod(t *testing.T) {
	t.Parallel()

	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	registration := server.NewRegistration("noop", 0, checker.NewNoopChecker())
	s.Register("test", registration)

	require.NoError(t, s.Observe("test", "livez", registration.Name))
	ob, _ := s.Observer("test", "livez")

	require.NotPanics(t, func() {
		_ = s.Start(t.Context())
	})

	require.Eventually(t, func() bool {
		return ob.Error() != nil
	}, time.Second, 10*time.Millisecond)
	require.ErrorIs(t, ob.Error(), probe.ErrInvalidPeriod)
}

func TestObserverKeepsFailuresWhenProbesReportTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := server.NewServer()
		t.Cleanup(func() { _ = s.Stop(context.Background()) })

		release := make(chan struct{})
		errDB := errors.New("db failed")
		cache := &dynamicChecker{}
		s.Register("test",
			server.NewRegistration("slow", time.Hour, testchecker.NewReleasableStartChecker(release)),
			server.NewRegistration("cache", period, cache),
			server.NewRegistration("db", time.Hour, checker.NewReadyChecker(errDB)),
			server.NewRegistration("invalid", 0, checker.NewNoopChecker()),
		)
		require.NoError(t, s.Observe("test", "readyz", "cache", "db", "invalid"))

		// Let the cache run again while the slow initial check holds up fan-out.
		time.AfterFunc(2*period, func() {
			close(release)
		})
		require.NoError(t, s.Start(t.Context()))
		synctest.Wait()

		err := s.Error("readyz")
		require.ErrorIs(t, err, errDB)
		require.ErrorIs(t, err, probe.ErrInvalidPeriod)

		errCache := errors.New("cache failed")
		cache.Set(errCache)
		time.Sleep(period)
		synctest.Wait()

		err = s.Error("readyz")
		require.ErrorIs(t, err, errCache)
		require.ErrorIs(t, err, errDB)
		require.ErrorIs(t, err, probe.ErrInvalidPeriod)
	})
}

func TestValidTCPChecker(t *testing.T) {
	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	checker := checker.NewTCPChecker(
		"www.google.com:80",
		timeout,
		checker.WithDialer(net.DefaultDialer),
	)
	r := server.NewRegistration("tcp-google", period, checker)
	s.Register("test", r)

	_ = s.Observe("test", "livez", r.Name)
	ob, _ := s.Observer("test", "livez")

	_ = s.Start(t.Context())

	testsubscriber.RequireObserverNoError(t, ob)
}

func TestInvalidAddressTCPChecker(t *testing.T) {
	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	checker := checker.NewTCPChecker("www.assaaasss.com:80", timeout)
	r := server.NewRegistration("tcp-assaaasss", period, checker)
	s.Register("test", r)

	_ = s.Observe("test", "livez", r.Name)
	ob, _ := s.Observer("test", "livez")

	_ = s.Start(t.Context())

	testsubscriber.RequireObserverError(t, ob)
	require.Error(t, ob.Errors()["tcp-assaaasss"])
}

func TestValidDBChecker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := sql.OpenDB(nil)
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
		s := server.NewServer()
		t.Cleanup(func() { _ = s.Stop(context.Background()) })

		checker := checker.NewDBChecker(db, timeout)
		r := server.NewRegistration("db", period, checker)
		s.Register("test", r)

		_ = s.Observe("test", "livez", r.Name)
		ob, _ := s.Observer("test", "livez")

		require.NoError(t, s.Start(t.Context()))
		synctest.Wait()

		require.NoError(t, ob.Error())

		ctx, cancel := context.WithTimeout(t.Context(), timeout)
		defer cancel()

		var one int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT 1").Scan(&one))
		require.Equal(t, 1, one)
	})
}

func TestInvalidDBChecker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		errQuery := errors.New("query failed")
		db := sql.OpenDB(func(context.Context) error {
			return errQuery
		})
		t.Cleanup(func() { _ = db.Close() })
		s := server.NewServer()
		t.Cleanup(func() { _ = s.Stop(context.Background()) })

		require.NoError(t, db.PingContext(t.Context()))
		checker := checker.NewDBChecker(db, timeout)
		r := server.NewRegistration("db", period, checker)
		s.Register("test", r)

		_ = s.Observe("test", "livez", r.Name)
		ob, _ := s.Observer("test", "livez")

		_ = s.Start(t.Context())
		synctest.Wait()

		require.Error(t, ob.Error())
		require.ErrorIs(t, ob.Error(), errQuery)
		require.ErrorIs(t, ob.Errors()["db"], errQuery)
	})
}

func TestValidReadyChecker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := server.NewServer()
		t.Cleanup(func() { _ = s.Stop(context.Background()) })

		errNotReady := errors.New("not ready")
		checker := checker.NewReadyChecker(errNotReady)
		r := server.NewRegistration("ready", period, checker)
		s.Register("test", r)

		_ = s.Observe("test", "livez", r.Name)
		ob, _ := s.Observer("test", "livez")

		_ = s.Start(t.Context())
		synctest.Wait()

		require.Error(t, ob.Error())

		checker.Ready()
		time.Sleep(period)
		synctest.Wait()

		require.NoError(t, ob.Error())
	})
}

func TestValidNoopChecker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := server.NewServer()
		t.Cleanup(func() { _ = s.Stop(context.Background()) })

		checker := checker.NewNoopChecker()
		r := server.NewRegistration("noop", period, checker)
		s.Register("test", r)

		_ = s.Observe("test", "livez", r.Name)
		ob, _ := s.Observer("test", "livez")

		_ = s.Start(t.Context())
		synctest.Wait()

		require.NoError(t, ob.Error())
	})
}

func TestObserverReportsUnhealthyProbes(t *testing.T) {
	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	cc := checker.NewHTTPChecker(test.StatusURL("400"), timeout)
	hr := server.NewRegistration("http1", period, cc)
	tc := checker.NewTCPChecker("google.com:9000", timeout)
	tr := server.NewRegistration("tcp1", period, tc)
	s.Register("test", hr, tr)

	_ = s.Observe("test", "livez", hr.Name, tr.Name)
	ob, _ := s.Observer("test", "livez")

	_ = s.Start(t.Context())

	testsubscriber.RequireObserverError(t, ob)
}

func TestValidObserver(t *testing.T) {
	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	cc := checker.NewHTTPChecker(test.StatusURL("200"), timeout)
	hr := server.NewRegistration("http", period, cc)
	tc := checker.NewTCPChecker("google.com:80", timeout)
	tr := server.NewRegistration("tcp", period, tc)
	s.Register("test", hr, tr)

	_ = s.Observe("test", "livez", hr.Name, tr.Name)
	ob, _ := s.Observer("test", "livez")

	_ = s.Start(t.Context())

	testsubscriber.RequireObserverNoError(t, ob)
}

func TestOneInvalidObserver(t *testing.T) {
	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	cc := checker.NewHTTPChecker(test.StatusURL("500"), timeout)
	hr := server.NewRegistration("http", period, cc)
	tc := checker.NewTCPChecker("google.com:80", timeout)
	tr := server.NewRegistration("tcp", period, tc)
	s.Register("test", hr, tr)

	_ = s.Observe("test", "livez", tr.Name)
	ob, _ := s.Observer("test", "livez")

	_ = s.Start(t.Context())

	testsubscriber.RequireObserverNoError(t, ob)
}

func TestObserveUnknownProbeNames(t *testing.T) {
	t.Parallel()

	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	cc := checker.NewHTTPChecker(test.StatusURL("200"), timeout)
	hr := server.NewRegistration("http", period, cc)
	tc := checker.NewTCPChecker("google.com:80", timeout)
	tr := server.NewRegistration("tcp", period, tc)
	s.Register("test", hr, tr)

	err := s.Observe("test", "livez", "http1", "tcp1")
	require.ErrorIs(t, err, server.ErrProbeNotFound)
	require.ErrorContains(t, err, "http1")
	require.ErrorContains(t, err, "tcp1")

	_, err = s.Observer("test", "livez")
	require.ErrorIs(t, err, server.ErrObserverNotFound)
}

func TestLivezObservers(t *testing.T) {
	t.Parallel()

	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	checker := checker.NewHTTPChecker(
		"https://www.google.com/",
		timeout,
		checker.WithRoundTripper(http.DefaultTransport),
	)
	r := server.NewRegistration("google", period, checker)
	s.Register("test", r)

	_ = s.Observe("test", "livez", r.Name)

	var names []string
	for name := range s.Observers("livez") {
		names = append(names, name)
		break
	}

	require.Equal(t, []string{"test"}, names)
}

func TestGRPCObservers(t *testing.T) {
	t.Parallel()

	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	checker := checker.NewHTTPChecker(
		"https://www.google.com/",
		timeout,
		checker.WithRoundTripper(http.DefaultTransport),
	)
	r := server.NewRegistration("google", period, checker)
	s.Register("test", r)

	_ = s.Observe("test", "livez", r.Name)

	var names []string
	for name := range s.Observers("grpc") {
		names = append(names, name)
		break
	}

	require.Empty(t, names)
	require.ErrorIs(t, s.Error("grpc"), server.ErrObserverNotFound)

	watcher, err := s.Watch("grpc")
	require.ErrorIs(t, err, server.ErrObserverNotFound)
	require.Nil(t, watcher)
}

func TestServerErrorJoinsObserverErrorsForKind(t *testing.T) {
	t.Parallel()

	s := server.NewServer()
	t.Cleanup(func() { _ = s.Stop(context.Background()) })

	errPayments := errors.New("payments unavailable")
	errSearch := errors.New("search unavailable")
	errIgnored := errors.New("ignored unavailable")
	paymentsReady := checker.NewReadyChecker(errPayments)
	searchReady := checker.NewReadyChecker(errSearch)
	ignoredReady := checker.NewReadyChecker(errIgnored)

	paymentsRegistration := server.NewRegistration("ready", time.Hour, paymentsReady)
	searchRegistration := server.NewRegistration("ready", time.Hour, searchReady)
	ignoredRegistration := server.NewRegistration("ready", time.Hour, ignoredReady)

	s.Register("payments", paymentsRegistration)
	s.Register("search", searchRegistration)
	s.Register("ignored", ignoredRegistration)

	require.NoError(t, s.Observe("payments", "grpc", paymentsRegistration.Name))
	require.NoError(t, s.Observe("search", "grpc", searchRegistration.Name))
	require.NoError(t, s.Observe("ignored", "livez", ignoredRegistration.Name))

	require.NoError(t, s.Start(t.Context()))

	require.Eventually(t, func() bool {
		err := s.Error("grpc")

		return errors.Is(err, errPayments) && errors.Is(err, errSearch)
	}, time.Second, 10*time.Millisecond)

	err := s.Error("grpc")
	require.ErrorContains(t, err, "payments:")
	require.ErrorContains(t, err, "search:")
	require.NotErrorIs(t, err, errIgnored)
}

func TestServerWatchWaitsForKindStatusChange(t *testing.T) {
	t.Parallel()

	s := server.NewServer()
	t.Cleanup(func() { _ = s.Stop(context.Background()) })

	checker := &dynamicChecker{}
	registration := server.NewRegistration("dynamic", 10*time.Millisecond, checker)
	s.Register("test", registration)

	require.NoError(t, s.Observe("test", "grpc", registration.Name))
	require.NoError(t, s.Start(t.Context()))

	watcher, err := s.Watch("grpc")
	require.NoError(t, err)
	defer watcher.Close()
	updates := watcher.Receive()
	require.NoError(t, receiveError(t, updates))

	errChanged := errors.New("changed")
	checker.Set(errChanged)

	require.ErrorIs(t, receiveMatchingError(t, updates, func(err error) bool {
		return errors.Is(err, errChanged)
	}), errChanged)

	watcher.Close()
	receiveClosed(t, updates)
}

func TestServerWatcherCoalescesPendingUpdates(t *testing.T) {
	t.Parallel()

	s := server.NewServer()
	t.Cleanup(func() { _ = s.Stop(context.Background()) })

	errNotReady := errors.New("not ready")
	checker := checker.NewReadyChecker(errNotReady)
	registration := server.NewRegistration("ready", time.Hour, checker)
	s.Register("test", registration)

	require.NoError(t, s.Observe("test", "grpc", registration.Name))
	require.NoError(t, s.Start(t.Context()))

	require.Eventually(t, func() bool {
		return errors.Is(s.Error("grpc"), errNotReady)
	}, time.Second, 10*time.Millisecond)

	watcher, err := s.Watch("grpc")
	require.NoError(t, err)
	updates := watcher.Receive()

	watcher.Close()
	require.ErrorIs(t, receiveError(t, updates), errNotReady)
	receiveClosed(t, updates)
}

func TestInvalidObservers(t *testing.T) {
	t.Parallel()

	s := server.NewServer()
	defer func() { _ = s.Stop(context.Background()) }()

	checker := checker.NewHTTPChecker(
		"https://www.google.com/",
		timeout,
		checker.WithRoundTripper(http.DefaultTransport),
	)
	r := server.NewRegistration("google", period, checker)
	s.Register("test", r)
	require.Error(t, s.Observe("bob", "livez", r.Name))

	_ = s.Observe("test", "livez", r.Name)
	_, err := s.Observer("bob", "livez")
	require.Error(t, err)
}

func receiveError(t *testing.T, updates <-chan error) error {
	t.Helper()

	select {
	case err, ok := <-updates:
		require.True(t, ok)
		return err
	case <-time.After(time.Second):
		require.Fail(t, "timed out waiting for observer update")
		return nil
	}
}

func receiveMatchingError(t *testing.T, updates <-chan error, match func(error) bool) error {
	t.Helper()

	timeout := time.After(time.Second)
	for {
		select {
		case err, ok := <-updates:
			require.True(t, ok)
			if match(err) {
				return err
			}
		case <-timeout:
			require.Fail(t, "timed out waiting for matching observer update")
			return nil
		}
	}
}

func receiveClosed(t *testing.T, updates <-chan error) {
	t.Helper()

	timeout := time.After(time.Second)
	for {
		select {
		case _, ok := <-updates:
			if !ok {
				return
			}
		case <-timeout:
			require.Fail(t, "timed out waiting for observer updates to close")
			return
		}
	}
}

type dynamicChecker struct {
	err error
	mux sync.RWMutex
}

func (c *dynamicChecker) Check(context.Context) error {
	c.mux.RLock()
	defer c.mux.RUnlock()

	return c.err
}

func (c *dynamicChecker) Set(err error) {
	c.mux.Lock()
	defer c.mux.Unlock()

	c.err = err
}
