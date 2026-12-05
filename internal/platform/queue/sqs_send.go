package queue

import (
	"context"
	"errors"
	"fmt"
	"strconv"
)

// plan splits items into batches of at most ten; on a FIFO queue a group appears at most once per batch and its entries land in
// increasing batch order. Entry ids are the position in the batch.
func plan(items []item, fifo bool) [][]item {
	var out [][]item
	last := map[string]int{}
	for _, it := range items {
		i := 0
		if fifo {
			if l, ok := last[it.group]; ok {
				i = l + 1
			}
		} else if n := len(out); n > 0 {
			i = n - 1
		}
		for i < len(out) && len(out[i]) >= sqsBatch {
			i++
		}
		for i >= len(out) {
			out = append(out, nil)
		}
		it.e.ID = strconv.Itoa(len(out[i]))
		out[i] = append(out[i], it)
		last[it.group] = i
	}
	return out
}

func (s *SQS) send(ctx context.Context, queue string, items []item, unsent map[int]bool) error {
	fifo := isFIFO(s.urls[queue])
	batches := plan(items, fifo)
	var errs []error
	for bi, batch := range batches {
		if err := ctx.Err(); err != nil {
			markAll(unsent, batches[bi:])
			return errors.Join(append(errs, err)...)
		}
		entries := make([]BatchEntry, len(batch))
		for i, it := range batch {
			entries[i] = it.e
		}
		res, err := s.client.SendBatch(ctx, s.urls[queue], entries)
		failed := false
		if err != nil {
			errs = append(errs, fmt.Errorf("queue: send to %q: %w", queue, err))
			markAll(unsent, batches[bi:bi+1])
			failed = true
		} else {
			failed = markFailed(unsent, batch, res, queue, &errs)
		}
		if failed && fifo {
			markAll(unsent, batches[bi+1:])
			break
		}
	}
	return errors.Join(errs...)
}

func markAll(unsent map[int]bool, batches [][]item) {
	for _, b := range batches {
		for _, it := range b {
			unsent[it.idx] = true
		}
	}
}

// markFailed marks the rejected entries; a rejection whose id matches no entry makes the whole batch unsent.
func markFailed(unsent map[int]bool, batch []item, res BatchResult, queue string, errs *[]error) bool {
	for _, f := range res.Failed {
		*errs = append(*errs, failure(queue, f))
		n, err := strconv.Atoi(f.ID)
		if err != nil || n < 0 || n >= len(batch) {
			markAll(unsent, [][]item{batch})
			continue
		}
		unsent[batch[n].idx] = true
	}
	return len(res.Failed) > 0
}

func failure(queue string, f BatchFailure) error {
	err := fmt.Errorf("queue: entry %s of %q rejected (%s)", f.ID, queue, f.Code)
	if !f.Retryable {
		return fmt.Errorf("%w: %w", ErrBadMessage, err)
	}
	return err
}
