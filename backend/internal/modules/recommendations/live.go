package recommendations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// The live scoring service (docs/recommendations.md §4.3) re-orders a shelf's candidates using
// models that need fresh context (the session's recent products). It is optional and guarded
// three ways, so it can never slow or break a page:
//   - feature flag recs.live_service must be on, and RECS_LIVE_URL set;
//   - each call has a hard RECS_LIVE_TIMEOUT (default 80 ms);
//   - a circuit breaker stops calling for a while after repeated failures.
//
// On any problem the shelf keeps Go's order. Only product ids and the pseudonymous subject id
// are sent; never a user id, name or contact detail.

// LiveFlag is the feature flag that switches live scoring on.
const LiveFlag = "recs.live_service"

const (
	breakerThreshold = 5                // consecutive failures that open the breaker
	breakerCooldown  = 30 * time.Second // how long it stays open before one trial call
	maxLiveBody      = 256 << 10
)

// ScoreRequest is the body of POST {RECS_LIVE_URL}/v1/score.
type ScoreRequest struct {
	Surface    string      `json:"surface"`
	SubjectID  string      `json:"subjectId,omitempty"`
	Context    []uuid.UUID `json:"contextProductIds"`
	Candidates []uuid.UUID `json:"candidateProductIds"`
}

// ScoreResponse holds a score per candidate; candidates it leaves out keep their place after
// the scored ones.
type ScoreResponse struct {
	Scores []struct {
		ProductID uuid.UUID `json:"productId"`
		Score     float64   `json:"score"`
	} `json:"scores"`
}

// breaker is a minimal consecutive-failure circuit breaker.
type breaker struct {
	mu        sync.Mutex
	failures  int
	openUntil time.Time
}

func (b *breaker) allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !now.Before(b.openUntil)
}

func (b *breaker) record(ok bool, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ok {
		b.failures = 0
		return
	}
	b.failures++
	if b.failures >= breakerThreshold {
		b.openUntil = now.Add(breakerCooldown)
		b.failures = 0
	}
}

// liveRerank returns ids re-ordered by the live service, or ids unchanged when live scoring is
// off, open-circuited, slow or failing.
func (s *Service) liveRerank(ctx context.Context, req ScoreRequest) []uuid.UUID {
	if s.d.Cfg.RecsLiveURL == "" || s.flags == nil || len(req.Candidates) < 2 || !s.breaker.allow(s.now()) || !s.flags(ctx, LiveFlag) {
		return req.Candidates
	}
	scores, err := s.score(ctx, req)
	s.breaker.record(err == nil, s.now())
	if err != nil {
		s.d.Logger.Warn("recs live scoring skipped", "surface", req.Surface, "err", err)
		return req.Candidates
	}
	return reorder(req.Candidates, scores)
}

func (s *Service) score(ctx context.Context, in ScoreRequest) (map[uuid.UUID]float64, error) {
	ctx, cancel := context.WithTimeout(ctx, s.d.Cfg.RecsLiveTimeout)
	defer cancel()
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.d.Cfg.RecsLiveURL+"/v1/score", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.d.Cfg.RecsAPIToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("live service answered %d", resp.StatusCode)
	}
	var out ScoreResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxLiveBody)).Decode(&out); err != nil {
		return nil, err
	}
	asked := make(map[uuid.UUID]bool, len(in.Candidates))
	for _, id := range in.Candidates {
		asked[id] = true
	}
	scores := map[uuid.UUID]float64{}
	for _, sc := range out.Scores {
		if asked[sc.ProductID] && finite([]float64{sc.Score}) { // never let the service add products
			scores[sc.ProductID] = sc.Score
		}
	}
	if len(scores) == 0 {
		return nil, errors.New("live service scored no candidates")
	}
	return scores, nil
}

// reorder puts scored ids first (highest score first, ties in the original order), then the rest
// in their original order.
func reorder(ids []uuid.UUID, scores map[uuid.UUID]float64) []uuid.UUID {
	out := append([]uuid.UUID(nil), ids...)
	sort.SliceStable(out, func(i, j int) bool {
		si, iok := scores[out[i]]
		sj, jok := scores[out[j]]
		if iok != jok {
			return iok
		}
		return iok && si > sj
	})
	return out
}
