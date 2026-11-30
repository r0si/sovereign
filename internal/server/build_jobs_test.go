package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/r0si/sovereign/internal/config"
	"github.com/r0si/sovereign/internal/db"
	"golang.org/x/sync/singleflight"
)

// newBuildTestServer builds a minimal Server with the build queue primed so
// jobs can be submitted and executed synchronously by the worker goroutine.
func newBuildTestServer(t *testing.T) *Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg := config.DefaultConfig()
	cfg.Server.DataDir = t.TempDir()
	s := &Server{
		db:               newContractDB(t),
		cfg:              cfg,
		ctx:              context.Background(),
		buildJobs:        make(map[string]*BuildJob),
		buildJobsMu:      sync.RWMutex{},
		wsClients:        make(map[*websocket.Conn]*wsClientConn),
		wsMutex:          sync.RWMutex{},
		operatorSessions: &operatorSessionTracker{sessions: make(map[uint]*WSOperatorSession)},
	}
	return s
}

// waitForBuildJob waits for the job to leave the "building" state.
//
// The status must be read while still holding the lock: completeBuildJob
// mutates the job from the build goroutine, so reading the field after
// RUnlock is a data race even though the map lookup was guarded.
func waitForBuildJob(t *testing.T, s *Server, jobID string, timeout time.Duration) *BuildJob {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.buildJobsMu.RLock()
		job, ok := s.buildJobs[jobID]
		var done *BuildJob
		if ok && job.Status != "building" {
			// Copy under the lock so the caller cannot race the worker either.
			snapshot := *job
			done = &snapshot
		}
		s.buildJobsMu.RUnlock()
		if !ok {
			t.Fatalf("job %s not found", jobID)
		}
		if done != nil {
			return done
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %s still building after %v", jobID, timeout)
	return nil
}

// TestBuildQueueSurvivesPanickingBuild verifies that a panicking buildFn
// marks the job failed AND the worker goroutine keeps processing the next
// queued build instead of dying with the panic.
func TestBuildQueueSurvivesPanickingBuild(t *testing.T) {
	s := newBuildTestServer(t)

	panicJob := s.startBuildJob("windows", "exe", "http://127.0.0.1:8080", 1, "panic.exe")
	if !s.submitBuild(panicJob, func(context.Context) (string, error) {
		panic("toolchain exploded")
	}, "windows", "exe", "http://127.0.0.1:8080", 1, "panic.exe") {
		t.Fatal("queue should accept the panicking build")
	}

	okJob := s.startBuildJob("linux", "elf", "http://127.0.0.1:8080", 1, "ok.elf")
	output := filepath.Join(s.extractAgentsDir(), "ok.elf")
	if !s.submitBuild(okJob, func(context.Context) (string, error) { return output, nil }, "linux", "elf", "http://127.0.0.1:8080", 1, "ok.elf") {
		t.Fatal("queue should accept the follow-up build")
	}

	donePanic := waitForBuildJob(t, s, panicJob.ID, 5*time.Second)
	if donePanic.Status != "failed" {
		t.Errorf("panic job status = %q, want failed", donePanic.Status)
	}
	if donePanic.Error == "" {
		t.Error("panic job should carry an error message")
	}

	doneOK := waitForBuildJob(t, s, okJob.ID, 5*time.Second)
	if doneOK.Status != "completed" {
		t.Errorf("follow-up job status = %q, want completed (queue must survive panic), error=%q", doneOK.Status, doneOK.Error)
	}
	if doneOK.Output == "" {
		t.Errorf("follow-up job should record output path")
	}
}

// TestBuildQueuePanicFailurePersistsLogEntry verifies the recover path also
// writes a BuildLog row so failed builds remain auditable.
func TestBuildQueuePanicWritesBuildLog(t *testing.T) {
	s := newBuildTestServer(t)

	job := s.startBuildJob("windows", "exe", "http://127.0.0.1:8080", 1, "panic.exe")
	if !s.submitBuild(job, func(context.Context) (string, error) {
		panic("boom")
	}, "windows", "exe", "http://127.0.0.1:8080", 1, "panic.exe") {
		t.Fatal("build queue should accept job")
	}
	waitForBuildJob(t, s, job.ID, 5*time.Second)

	var count int64
	if err := s.db.Model(&db.BuildLog{}).Where("status = ? AND filename = ?", "failed", "panic.exe").Count(&count).Error; err != nil {
		t.Fatalf("count build logs: %v", err)
	}
	if count == 0 {
		t.Error("expected a failed BuildLog entry after a panicking build")
	}
}

func TestBuildContextSingleflightWaiterCancellation(t *testing.T) {
	s := newBuildTestServer(t)
	s.buildCache = newCacheForTest(t, 1<<20, 8)
	key := cacheTestKey('a')
	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	defer cancelLeader()
	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	defer cancelWaiter()
	started := make(chan struct{})
	release := make(chan struct{})
	var builds atomic.Int32
	buildFn := func(context.Context) (string, error) {
		builds.Add(1)
		close(started)
		<-release
		return writeCacheSource(t, []byte("shared")), nil
	}
	leader := s.startBuildJobWithProfile("linux", "elf", "https://c2.example", 1, "leader.elf", "", "", key, 0)
	waiter := s.startBuildJobWithProfile("linux", "elf", "https://c2.example", 1, "waiter.elf", "", "", key, 0)
	go s.runBuildAndUpdateJob(leaderCtx, leader, buildFn, "linux", "elf", "https://c2.example", 1, leader.Filename)
	<-started
	go s.runBuildAndUpdateJob(waiterCtx, waiter, buildFn, "linux", "elf", "https://c2.example", 1, waiter.Filename)
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.buildJobsMu.RLock()
		building := waiter.Phase == "building"
		s.buildJobsMu.RUnlock()
		if building {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("waiter did not reach singleflight")
		}
		time.Sleep(time.Millisecond)
	}
	cancelWaiter()
	if done := waitForBuildJob(t, s, waiter.ID, 5*time.Second); done.Status != "failed" || !strings.Contains(done.Error, context.Canceled.Error()) {
		t.Fatalf("canceled waiter = %+v", done)
	}
	s.buildJobsMu.RLock()
	leaderStatus := leader.Status
	s.buildJobsMu.RUnlock()
	if leaderStatus != "building" || builds.Load() != 1 {
		t.Fatalf("waiter cancellation affected shared build: status=%s builds=%d", leaderStatus, builds.Load())
	}
	close(release)
	if done := waitForBuildJob(t, s, leader.ID, 5*time.Second); done.Status != "completed" {
		t.Fatalf("shared leader failed after waiter cancellation: %+v", done)
	}
}

func TestBuildContextSingleflightLeaderCancellation(t *testing.T) {
	s := newBuildTestServer(t)
	s.buildCache = newCacheForTest(t, 1<<20, 8)
	key := cacheTestKey('b')
	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	defer cancelLeader()
	started := make(chan struct{})
	release := make(chan struct{})
	var builds atomic.Int32
	buildFn := func(context.Context) (string, error) {
		builds.Add(1)
		close(started)
		<-release
		return writeCacheSource(t, []byte("shared")), nil
	}
	leader := s.startBuildJobWithProfile("linux", "elf", "https://c2.example", 1, "leader.elf", "", "", key, 0)
	waiter := s.startBuildJobWithProfile("linux", "elf", "https://c2.example", 1, "waiter.elf", "", "", key, 0)
	go s.runBuildAndUpdateJob(leaderCtx, leader, buildFn, "linux", "elf", "https://c2.example", 1, leader.Filename)
	<-started
	go s.runBuildAndUpdateJob(context.Background(), waiter, buildFn, "linux", "elf", "https://c2.example", 1, waiter.Filename)
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.buildJobsMu.RLock()
		building := waiter.Phase == "building"
		s.buildJobsMu.RUnlock()
		if building {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("waiter did not reach singleflight")
		}
		time.Sleep(time.Millisecond)
	}
	cancelLeader()
	close(release)
	for _, job := range []*BuildJob{leader, waiter} {
		if done := waitForBuildJob(t, s, job.ID, 5*time.Second); done.Status != "failed" || !strings.Contains(done.Error, context.Canceled.Error()) {
			t.Fatalf("shared cancellation job %s = %+v", job.ID, done)
		}
	}
	if builds.Load() != 1 {
		t.Fatalf("buildFn called %d times, want 1", builds.Load())
	}
}

func TestBuildContextLeaderCancellationWaitsForCacheCopy(t *testing.T) {
	s := newBuildTestServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	s.ctx = ctx
	defer cancel()
	cache := newCacheForTest(t, 1<<20, 8)
	s.buildCache = cache
	key := cacheTestKey('c')
	copyStarted := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseCopy := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseCopy()
	cache.beforeCopy = func() {
		close(copyStarted)
		<-release
	}
	job := s.startBuildJobWithProfile("linux", "elf", "https://c2.example", 1, "copy-cancel.elf", "", "", key, 0)
	if !s.submitBuild(job, func(context.Context) (string, error) {
		return writeCacheSource(t, []byte("copy-artifact")), nil
	}, "linux", "elf", "https://c2.example", 1, job.Filename) {
		t.Fatal("queue rejected build")
	}
	select {
	case <-copyStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("cache copy did not start")
	}
	cancel()
	workersDone := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(workersDone)
	}()
	select {
	case <-workersDone:
		t.Fatal("worker shutdown finished while cache copy was still running")
	case <-time.After(50 * time.Millisecond):
	}
	s.buildJobsMu.RLock()
	status := job.Status
	s.buildJobsMu.RUnlock()
	if status != "building" {
		t.Fatalf("leader returned before cache copy completed: %s", status)
	}
	releaseCopy()
	if done := waitForBuildJob(t, s, job.ID, 5*time.Second); done.Status != "failed" || !strings.Contains(done.Error, context.Canceled.Error()) {
		t.Fatalf("canceled cache-copy job = %+v", done)
	}
	select {
	case <-workersDone:
	case <-time.After(5 * time.Second):
		t.Fatal("worker shutdown did not finish after cache copy")
	}
	if cached, ok := cache.Get(key); !ok || fileDigest(t, cached) != fileDigest(t, writeCacheSource(t, []byte("copy-artifact"))) {
		t.Fatal("shared cache copy did not finish")
	}
}

func TestBuildJobCacheHitEvictionFallsBackToBuild(t *testing.T) {
	s := newBuildTestServer(t)
	cache := newCacheForTest(t, 1<<20, 8)
	s.buildCache = cache
	key := cacheTestKey('d')
	if err := cache.Put(key, writeCacheSource(t, []byte("old-cache"))); err != nil {
		t.Fatal(err)
	}
	cache.Get(key)
	s.buildArtifactMaterializer = func(cachePath, finalPath string) (string, error) {
		if err := os.Remove(cachePath); err != nil {
			t.Fatal(err)
		}
		if err := cache.ClearEntry(key); err != nil {
			t.Fatal(err)
		}
		return materializeBuildArtifact(cachePath, finalPath)
	}
	job := s.startBuildJobWithProfile("linux", "elf", "https://c2.example", 1, "evicted-hit.elf", "", "", key, 0)
	builds := 0
	s.runBuildAndUpdateJob(context.Background(), job, func(context.Context) (string, error) {
		builds++
		return writeCacheSource(t, []byte("rebuilt")), nil
	}, "linux", "elf", "https://c2.example", 1, job.Filename)
	if builds != 1 || job.Status != "completed" {
		t.Fatalf("evicted cache hit did not rebuild: builds=%d job=%+v", builds, job)
	}
	newPath, ok := cache.Get(key)
	if !ok || fileDigest(t, newPath) != fileDigest(t, writeCacheSource(t, []byte("rebuilt"))) {
		t.Fatal("fallback build did not repopulate the cache")
	}
}

func TestBuildJobCanceledCacheHitRemovesMaterializedArtifact(t *testing.T) {
	t.Run("before-lookup", func(t *testing.T) {
		s := newBuildTestServer(t)
		cache := newCacheForTest(t, 1<<20, 8)
		s.buildCache = cache
		key := cacheTestKey('e')
		if err := cache.Put(key, writeCacheSource(t, []byte("cached"))); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		job := s.startBuildJobWithProfile("linux", "elf", "https://c2.example", 1, "canceled-hit.elf", "", "", key, 0)
		called := false
		s.runBuildAndUpdateJob(ctx, job, func(context.Context) (string, error) {
			called = true
			return "", nil
		}, "linux", "elf", "https://c2.example", 1, job.Filename)
		if called || job.Status != "failed" || !strings.Contains(job.Error, context.Canceled.Error()) {
			t.Fatalf("pre-canceled cache hit: called=%v job=%+v", called, job)
		}
	})

	t.Run("during-materialization", func(t *testing.T) {
		s := newBuildTestServer(t)
		cache := newCacheForTest(t, 1<<20, 8)
		s.buildCache = cache
		key := cacheTestKey('f')
		if err := cache.Put(key, writeCacheSource(t, []byte("cached"))); err != nil {
			t.Fatal(err)
		}
		cachePath, _ := cache.Get(key)
		started := make(chan struct{})
		release := make(chan struct{})
		s.buildArtifactMaterializer = func(cachePath, finalPath string) (string, error) {
			close(started)
			<-release
			return materializeBuildArtifact(cachePath, finalPath)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		job := s.startBuildJobWithProfile("linux", "elf", "https://c2.example", 1, "canceled-hit.elf", "", "", key, 0)
		done := make(chan struct{})
		go func() {
			s.runBuildAndUpdateJob(ctx, job, func(context.Context) (string, error) {
				t.Error("canceled cache hit invoked a build")
				return "", nil
			}, "linux", "elf", "https://c2.example", 1, job.Filename)
			close(done)
		}()
		<-started
		cancel()
		close(release)
		<-done
		if job.Status != "failed" || !strings.Contains(job.Error, context.Canceled.Error()) {
			t.Fatalf("cache hit canceled during materialization: %+v", job)
		}
		finalPath := s.jobOutputPath(job, cachePath)
		if _, err := os.Stat(finalPath); !os.IsNotExist(err) {
			t.Fatalf("canceled cache hit left artifact %s: %v", finalPath, err)
		}
		if _, ok := cache.Get(key); !ok {
			t.Fatal("canceled cache hit removed the cache entry")
		}
	})
}

func TestBuildJobRemovesArtifactReturnedWithError(t *testing.T) {
	for _, cached := range []bool{false, true} {
		t.Run(fmt.Sprintf("cached=%v", cached), func(t *testing.T) {
			s := newBuildTestServer(t)
			cache := newCacheForTest(t, 1<<20, 8)
			s.buildCache = cache
			key := ""
			if cached {
				key = cacheTestKey('1')
			}
			artifact := writeCacheSource(t, []byte("unpublished"))
			job := s.startBuildJobWithProfile("linux", "elf", "https://c2.example", 1, "error-artifact.elf", "", "", key, 0)
			s.runBuildAndUpdateJob(context.Background(), job, func(context.Context) (string, error) {
				return artifact, context.Canceled
			}, "linux", "elf", "https://c2.example", 1, job.Filename)
			if job.Status != "failed" || !strings.Contains(job.Error, context.Canceled.Error()) {
				t.Fatalf("artifact-plus-error job = %+v", job)
			}
			if _, err := os.Stat(artifact); !os.IsNotExist(err) {
				t.Fatalf("artifact returned with error was not removed: %v", err)
			}
			if stats := cache.Stats(); stats.Entries != 0 {
				t.Fatalf("failed build populated cache: %+v", stats)
			}
		})
	}
}

func TestBuildContextCanceledLeaderConsumesSuccessfulResult(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	flight := &buildFlight{active: true, generation: 1, changed: make(chan struct{})}
	flight.setLeader("leader", 1)
	artifact := writeCacheSource(t, []byte("published-after-final-check"))
	results := make(chan singleflight.Result, 1)
	results <- singleflight.Result{Val: buildArtifact{leaderID: "leader", builtPath: artifact}}
	result, consumed, err := waitCanceledBuild(ctx, results, flight, 1, "leader")
	if !consumed || result.Err != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled leader result: consumed=%v result=%+v error=%v", consumed, result, err)
	}
	s := &Server{}
	s.cleanupCanceledBuildResult(result, "leader")
	if _, err := os.Stat(artifact); err != nil {
		t.Fatalf("shared fallback was removed before waiters copied it: %v", err)
	}
	s.transientArtifactsMu.Lock()
	_, retained := s.transientArtifacts[artifact]
	s.transientArtifacts[artifact] = time.Now().Add(-time.Second)
	s.transientArtifactsMu.Unlock()
	if !retained {
		t.Fatal("shared fallback was not transferred to deferred cleanup")
	}
	s.sweepBuildJobsOnce()
	if _, err := os.Stat(artifact); !os.IsNotExist(err) {
		t.Fatalf("deferred cleanup did not remove shared fallback: %v", err)
	}
}

func TestBuildContextCanceledResultDoesNotRemoveWaiterArtifact(t *testing.T) {
	artifact := writeCacheSource(t, []byte("leader-owned"))
	s := &Server{}
	s.cleanupCanceledBuildResult(singleflight.Result{Val: buildArtifact{leaderID: "leader", builtPath: artifact}}, "waiter")
	if _, err := os.Stat(artifact); err != nil {
		t.Fatalf("waiter removed the leader's artifact: %v", err)
	}
}

type cancelAfterCacheContext struct {
	context.Context
	done   chan struct{}
	checks int
}

func (c *cancelAfterCacheContext) Done() <-chan struct{} { return c.done }

func (c *cancelAfterCacheContext) Err() error {
	c.checks++
	if c.checks == 4 {
		close(c.done)
		return nil
	}
	if c.checks >= 5 {
		return context.Canceled
	}
	return nil
}

func TestBuildContextCanceledLeaderRetainsWaiterFallback(t *testing.T) {
	s := newBuildTestServer(t)
	s.buildCache = newCacheForTest(t, 8, 8) // Force Put failure so cachePath == builtPath.
	key := cacheTestKey('2')
	leaderCtx := &cancelAfterCacheContext{Context: context.Background(), done: make(chan struct{})}
	started := make(chan struct{})
	release := make(chan struct{})
	builtPaths := make(chan string, 1)
	buildFn := func(context.Context) (string, error) {
		path := writeCacheSource(t, []byte("shared fallback artifact"))
		builtPaths <- path
		close(started)
		<-release
		return path, nil
	}
	leader := s.startBuildJobWithProfile("linux", "elf", "https://c2.example", 1, "leader.elf", "", "", key, 0)
	waiter := s.startBuildJobWithProfile("linux", "elf", "https://c2.example", 1, "waiter.elf", "", "", key, 0)
	go s.runBuildAndUpdateJob(leaderCtx, leader, buildFn, "linux", "elf", "https://c2.example", 1, leader.Filename)
	<-started
	go s.runBuildAndUpdateJob(context.Background(), waiter, buildFn, "linux", "elf", "https://c2.example", 1, waiter.Filename)
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.buildJobsMu.RLock()
		building := waiter.Phase == "building"
		s.buildJobsMu.RUnlock()
		if building {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("waiter did not join the shared flight")
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	if done := waitForBuildJob(t, s, leader.ID, 5*time.Second); done.Status != "failed" || !strings.Contains(done.Error, context.Canceled.Error()) {
		t.Fatalf("canceled leader = %+v", done)
	}
	if done := waitForBuildJob(t, s, waiter.ID, 5*time.Second); done.Status != "completed" {
		t.Fatalf("waiter lost shared fallback: %+v", done)
	}
	builtPath := <-builtPaths
	if fileDigest(t, waiter.Output) != fileDigest(t, builtPath) {
		t.Fatal("waiter materialized the wrong fallback bytes")
	}
	if _, err := os.Stat(builtPath); err != nil {
		t.Fatalf("shared fallback was unlinked before deferred cleanup: %v", err)
	}
	s.transientArtifactsMu.Lock()
	_, retained := s.transientArtifacts[builtPath]
	s.transientArtifacts[builtPath] = time.Now().Add(-time.Second)
	s.transientArtifactsMu.Unlock()
	if !retained {
		t.Fatal("shared fallback was not registered for deferred cleanup")
	}
	s.sweepBuildJobsOnce()
	if _, err := os.Stat(builtPath); !os.IsNotExist(err) {
		t.Fatalf("deferred cleanup did not remove shared fallback: %v", err)
	}
}
