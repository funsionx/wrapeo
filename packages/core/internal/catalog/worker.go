package catalog

import (
	"context"
	"errors"
	"log"
	"math/rand/v2"
	"net/http"
	"time"

	"wrapeo/packages/core/internal/embedding"
	"wrapeo/packages/core/internal/postgres"
)

func (h *Hybrid) RunWorker(ctx context.Context) {
	tick := time.NewTicker(min(time.Second, h.config.Reconcile))
	defer tick.Stop()
	var nextReconcile time.Time
	var providerReadyAt time.Time
	for ctx.Err() == nil {
		if !time.Now().Before(nextReconcile) {
			count, err := h.store.EnqueueEmbeddings(ctx, h.profileID, h.config.Dimensions)
			nextReconcile = time.Now().Add(h.config.Reconcile)
			if err != nil && ctx.Err() == nil {
				log.Print("embedding worker failed kind=enqueue")
				nextReconcile = time.Now().Add(min(h.config.Reconcile, time.Second))
			} else if count != 0 {
				log.Printf("embedding jobs enqueued count=%d", count)
			}
		}
		if !time.Now().Before(providerReadyAt) {
			job, err := h.store.ClaimEmbedding(ctx, h.profileID, h.config.Lease)
			if err != nil && ctx.Err() == nil {
				log.Print("embedding worker failed kind=claim")
			}
			if err == nil && job != nil {
				pause := h.embedJob(ctx, *job)
				providerReadyAt = time.Now().Add(pause)
				continue
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (h *Hybrid) embedJob(ctx context.Context, job postgres.EmbeddingJob) time.Duration {
	start := time.Now()
	var vector []float32
	var err error
	sent, lockErr := h.store.WithPublicEmbedding(ctx, job, func() {
		request, cancel := context.WithTimeout(ctx, h.config.WorkerTimeout)
		defer cancel()
		vector, err = h.client.Embed(request, h.config.DocumentPrefix+job.Slug+"\n"+job.Description)
	})
	if ctx.Err() != nil {
		return 0
	}
	if lockErr != nil {
		log.Printf("embedding worker failed kind=dispatch attempt=%d", job.Attempt)
		return time.Second
	}
	if !sent {
		if err := h.store.RetryEmbedding(ctx, h.profileID, job, time.Second); err != nil {
			log.Printf("embedding worker failed kind=reschedule attempt=%d", job.Attempt)
		}
		return 0
	}
	if err == nil {
		updated, err := h.store.CompleteEmbedding(ctx, h.profileID, job, vector)
		if err != nil {
			log.Printf("embedding worker failed kind=complete attempt=%d duration=%s", job.Attempt, time.Since(start))
		} else if updated {
			log.Printf("embedding indexed count=1 attempt=%d duration=%s", job.Attempt, time.Since(start))
		}
		return 0
	}

	var failure *embedding.Error
	errors.As(err, &failure)
	delay := retryDelay(job.Attempt, failure)
	log.Printf("embedding worker failed kind=%s attempt=%d duration=%s retry_in=%s", err, job.Attempt, time.Since(start), delay)
	if err := h.store.RetryEmbedding(ctx, h.profileID, job, delay); err != nil && ctx.Err() == nil {
		log.Printf("embedding worker failed kind=retry attempt=%d", job.Attempt)
	}
	if failure != nil && failure.StatusCode == http.StatusTooManyRequests {
		return delay
	}
	if failure == nil || !failure.Temporary {
		return time.Minute
	}
	return time.Second
}

func retryDelay(attempt int, failure *embedding.Error) time.Duration {
	if failure == nil || !failure.Temporary {
		return 15*time.Minute + time.Duration(rand.Float64()*float64(time.Minute))
	}
	base := time.Second << min(attempt-1, 9)
	jittered := min(5*time.Minute, base+time.Duration(rand.Float64()*float64(base)/2))
	return max(jittered, failure.RetryAfter)
}
