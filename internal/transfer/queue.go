package transfer

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"
	"herodl/internal/store"
)

type Job struct {
	Request
	ID                    int
	Status, Error         string
	Done, Total, Received int64
	Elapsed               time.Duration
	Speed, Peak           float64
}

func (j Job) Average() float64 {
	if j.Elapsed <= 0 {
		return 0
	}
	return float64(j.Received) / j.Elapsed.Seconds()
}
func (j Job) ETA() time.Duration {
	if j.Speed <= 0 || j.Total <= j.Done {
		return 0
	}
	return time.Duration(float64(j.Total-j.Done) / j.Speed * 1e9)
}

type task struct {
	Job
	cancel      context.CancelFunc
	start, last time.Time
	base        int64
}

func (t *task) snapshot() Job {
	j := t.Job
	if t.cancel != nil {
		j.Elapsed += time.Since(t.start)
		if time.Since(t.last) > 2*time.Second {
			j.Speed = 0
		}
	}
	return j
}

type Options struct {
	Refresh func(context.Context, *http.Client, Request) (Request, error)
	Max     int
	Limit   int64
	Client  func(string) (*http.Client, error)
	Traffic func(int, int64)
}
type Queue struct {
	mu      sync.Mutex
	path    string
	items   []*task
	wg      sync.WaitGroup
	opts    Options
	global  *rate.Limiter
	active  int
	closed  bool
	saveErr error
}

func Load(path string, opts Options) (*Queue, error) {
	q := &Queue{path: path}
	q.configure(opts)
	var jobs []Job
	if err := store.Read(path, &jobs); err != nil {
		return nil, err
	}
	for _, j := range jobs {
		if j.Status == "running" {
			j.Status = "queued"
		}
		j.Speed = 0
		q.items = append(q.items, &task{Job: j})
	}
	return q, nil
}
func (q *Queue) configure(opts Options) {
	opts.Max = max(1, min(32, opts.Max))
	if q.global == nil {
		q.global = Limit(opts.Limit)
		if q.global == nil {
			q.global = rate.NewLimiter(rate.Inf, 32<<10)
		}
	} else if opts.Limit != q.opts.Limit {
		l := rate.Inf
		if next := Limit(opts.Limit); next != nil {
			l = next.Limit()
			q.global.SetBurst(next.Burst())
		} else {
			q.global.SetBurst(32 << 10)
		}
		q.global.SetLimit(l)
	}
	q.opts = opts
}
func (q *Queue) Start(opts Options) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.configure(opts)
	q.schedule()
}
func (q *Queue) jobs() []Job {
	jobs := make([]Job, len(q.items))
	for i, t := range q.items {
		jobs[i] = t.snapshot()
	}
	return jobs
}
func (q *Queue) Jobs() []Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.jobs()
}

// TryJobs lets the renderer keep its previous frame during a disk flush.
func (q *Queue) TryJobs() ([]Job, bool) {
	if !q.mu.TryLock() {
		return nil, false
	}
	defer q.mu.Unlock()
	return q.jobs(), true
}
func (q *Queue) save() error {
	q.saveErr = store.Write(q.path, q.jobs())
	return q.saveErr
}

func (q *Queue) Add(requests []Request) ([]int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return nil, errors.New("queue closed")
	}
	var id int
	paths := map[string]bool{}
	for _, t := range q.items {
		id = max(id, t.ID)
		if t.Status != "canceled" && t.Status != "complete" {
			paths[t.Path] = true
		}
	}
	var tasks []*task
	var ids []int
	for _, r := range requests {
		if err := r.Validate(); err != nil {
			return nil, err
		}
		p, err := filepath.Abs(r.Path)
		if err != nil {
			return nil, err
		}
		r.Path = p
		if paths[p] {
			return nil, fmt.Errorf("%s is already queued; resume the existing job", p)
		}
		paths[p] = true
		id++
		ids = append(ids, id)
		tasks = append(tasks, &task{Job: Job{Request: r, ID: id, Status: "queued", Total: -1}})
	}
	q.items = append(q.items, tasks...)
	if err := q.save(); err != nil {
		q.items = q.items[:len(q.items)-len(tasks)]
		return nil, err
	}
	return ids, nil
}

func (q *Queue) schedule() {
	if q.closed {
		return
	}
	for _, t := range q.items {
		if q.active >= q.opts.Max {
			return
		}
		if t.Status != "queued" || t.cancel != nil {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		t.cancel = cancel
		t.start = time.Now()
		t.last, t.base = t.start, t.Received
		t.Status, t.Error = "running", ""
		q.active++
		q.wg.Add(1)
		go q.run(ctx, t, q.opts, q.global)
	}
}
func (q *Queue) run(ctx context.Context, t *task, opts Options, global *rate.Limiter) {
	defer q.wg.Done()
	var client *http.Client
	var err error
	if opts.Client != nil {
		client, err = opts.Client(t.Proxy)
	}
	req := t.Request
	if err == nil && opts.Refresh != nil && req.Source != "" && req.Headers == nil {
		req, err = opts.Refresh(ctx, client, req)
	}
	if err == nil {
		e := Engine{Client: client, Global: global, Report: func(p Progress) {
			q.mu.Lock()
			t.Done, t.Total = p.Done, p.Total
			t.Received += p.Delta
			if dt := time.Since(t.last); dt >= 250*time.Millisecond {
				t.Speed = float64(t.Received-t.base) / dt.Seconds()
				t.Peak = max(t.Peak, t.Speed)
				t.last, t.base = time.Now(), t.Received
			}
			q.mu.Unlock()
			if opts.Traffic != nil && p.Delta > 0 {
				opts.Traffic(t.ID, p.Delta)
			}
		}}
		err = e.Download(ctx, req)
	}
	if client != nil {
		client.CloseIdleConnections()
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	t.Elapsed += time.Since(t.start)
	t.Peak = max(t.Peak, t.Average())
	t.Speed = 0
	t.cancel()
	t.cancel = nil
	q.active--
	switch {
	case err == nil:
		t.Status = "complete"
		t.Total = t.Done
	case t.Status == "canceled":
		t.discard()
	case t.Status == "running":
		t.Status, t.Error = "failed", err.Error()
	}
	q.save()
	q.schedule()
}

func (t *task) ownsPart() bool {
	var prev state
	return store.Read(Partial(t.Path)+".json", &prev) == nil && prev.Key == t.Request.key()
}
func (t *task) discard() {
	if t.ownsPart() {
		os.Remove(Partial(t.Path))
		os.Remove(Partial(t.Path) + ".json")
	}
	t.Done = 0
}
func (t *task) move(path string) error {
	dst, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if dst == t.Path {
		return nil
	}
	if err = os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	for _, p := range []string{dst, Partial(dst), Partial(dst) + ".json"} {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("destination unavailable: %s", p)
		}
	}
	if t.Status == "complete" {
		if err = os.Rename(t.Path, dst); err != nil {
			return err
		}
	} else if t.ownsPart() {
		src, part := Partial(t.Path), Partial(dst)
		if err = os.Rename(src, part); err != nil {
			return err
		}
		if err = os.Rename(src+".json", part+".json"); err != nil {
			_ = os.Rename(part, src)
			return err
		}
	}
	t.Path = dst
	return nil
}
func (q *Queue) Action(id int, action, value string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, t := range q.items {
		if t.ID != id {
			continue
		}
		switch action {
		case "limit", "segments", "proxy":
			if t.cancel != nil {
				return errors.New("pause the transfer first")
			}
			r := t.Request
			var err error
			switch action {
			case "limit":
				r.Limit, err = strconv.ParseInt(value, 10, 64)
			case "segments":
				r.Segments, err = strconv.Atoi(value)
			case "proxy":
				r.Proxy = value
			}
			if err != nil {
				return err
			}
			if err := r.Validate(); err != nil {
				return err
			}
			t.Request = r
		case "pause", "cancel":
			if t.Status == "complete" || t.Status == "canceled" {
				return errors.New("already finished")
			}
			t.Status = "paused"
			if action == "cancel" {
				t.Status = "canceled"
			}
			if t.cancel != nil {
				t.cancel()
			} else if action == "cancel" {
				t.discard()
			}
		case "resume", "retry":
			if t.Status == "complete" || t.Status == "running" {
				return errors.New("already running or complete")
			}
			for _, other := range q.items {
				if other != t && other.Path == t.Path && other.Status != "complete" && other.Status != "canceled" {
					return errors.New("destination already queued")
				}
			}
			t.Status, t.Error = "queued", ""
		case "rename", "folder":
			if t.cancel != nil {
				return errors.New("pause the transfer first")
			}
			if value == "" {
				return errors.New("empty destination")
			}
			dst := filepath.Join(value, filepath.Base(t.Path))
			if action == "rename" {
				if value != filepath.Base(value) || !filepath.IsLocal(value) || value == "." {
					return errors.New("enter a filename only")
				}
				dst = filepath.Join(filepath.Dir(t.Path), value)
			}
			dst, err := filepath.Abs(dst)
			if err != nil {
				return err
			}
			for _, other := range q.items {
				if other != t && other.Path == dst && other.Status != "canceled" {
					return errors.New("destination already queued")
				}
			}
			if err = t.move(dst); err != nil {
				return err
			}
		default:
			return errors.New("unknown action")
		}
		return q.save()
	}
	return fmt.Errorf("no job %d", id)
}

func (q *Queue) Wait() { q.wg.Wait() }
func (q *Queue) Close() error {
	q.mu.Lock()
	q.closed = true
	for _, t := range q.items {
		if t.cancel != nil {
			if t.Status == "running" {
				t.Status = "queued"
			}
			t.cancel()
		}
	}
	q.mu.Unlock()
	q.Wait()
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.save()
}
