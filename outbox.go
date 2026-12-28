package main

import (
	"context"
	"crypto/rand"
	"maps"
	"sync"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnimail/internal/service"
)

const (
	maxSending    = 8
	maxReceipts   = 256
	sendTimeout   = 3 * time.Minute
	receiptTTL    = 2 * time.Minute
	receiptWait   = 8 * time.Second // Shorter than the native HTTP write timeout.
	sendUncertain = mailbox.SendUnconfirmed
)

type receiptQuery struct {
	Job string `json:"job"`
}

type sendResult struct {
	Job     string `json:"job,omitempty"`
	ID      string `json:"id"`
	Warning string `json:"warning"`
	Error   string `json:"error"`
}

// Only opaque lookup keys and receipts survive completion. Polling never
// submits a message, even if a previous request was interrupted.
type sendJob struct {
	done    chan struct{}
	expired <-chan struct{}
	result  sendResult
}

type outbox struct {
	app    context.Context
	send   func(context.Context, service.WriteInput) service.Receipt
	mu     sync.Mutex
	active int
	jobs   map[string]*sendJob
}

func newOutbox(app context.Context, send func(context.Context, service.WriteInput) service.Receipt) *outbox {
	return &outbox{app: app, send: send, jobs: make(map[string]*sendJob)}
}

func (o *outbox) start(ctx context.Context, in service.WriteInput) sendResult {
	if !in.Confirm {
		return sendResult{Error: "请先核对收件人并确认发送"}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.app.Err() != nil || ctx.Err() != nil {
		return sendResult{Error: "操作已取消，请刷新后重试"}
	}
	if o.active >= maxSending || len(o.jobs) >= maxReceipts {
		return sendResult{Error: "发送任务过多，请稍后再发送"}
	}
	// The request can end as soon as the job ID is returned. Only the app
	// lifecycle and the overall deadline may cancel a confirmed submission.
	task, cancel := context.WithTimeout(o.app, sendTimeout)
	key := rand.Text()
	job := &sendJob{done: make(chan struct{}), expired: task.Done()}
	o.jobs[key] = job
	o.active++
	go func() {
		defer cancel()
		defer func() {
			if recover() != nil || task.Err() != nil && job.result.ID == "" {
				job.result = sendResult{Error: sendUncertain}
			}
			o.mu.Lock()
			o.active--
			close(job.done)
			o.mu.Unlock()
			time.AfterFunc(receiptTTL, func() {
				o.mu.Lock()
				delete(o.jobs, key)
				o.mu.Unlock()
			})
		}()
		r := o.send(task, in)
		job.result = sendResult{ID: r.ID, Warning: r.Warning, Error: r.Error}
	}()
	return sendResult{Job: key}
}

func (o *outbox) receipt(ctx context.Context, query receiptQuery) sendResult {
	o.mu.Lock()
	job := o.jobs[query.Job]
	o.mu.Unlock()
	if job == nil {
		return sendResult{Error: sendUncertain}
	}
	select {
	case <-job.done:
	case <-job.expired:
	case <-ctx.Done():
		return sendResult{Job: query.Job}
	case <-time.After(receiptWait):
		return sendResult{Job: query.Job}
	}
	// A completed job also releases its deadline timer. Prefer a confirmed
	// SMTP receipt if both channels are ready.
	select {
	case <-job.done:
		return job.result
	default:
		return sendResult{Error: sendUncertain}
	}
}

// Called after application cancellation. Give active sends a bounded chance
// to close their transports and record any already acknowledged delivery.
func (o *outbox) wait() {
	o.mu.Lock()
	remaining := maps.Clone(o.jobs)
	o.mu.Unlock()
	until := time.After(2 * time.Second)
	for _, job := range remaining {
		select {
		case <-job.done:
		case <-until:
			return
		}
	}
}
