package control

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type adapterStub struct {
	preflight func(context.Context, Candidate) (Baseline, error)
	start     func(context.Context, Candidate, string, string) (Observation, error)
	inspect   func(context.Context, string) (Observation, error)
	stop      func(context.Context, string, string) (Observation, error)
}

func (stub adapterStub) Preflight(ctx context.Context, candidate Candidate) (Baseline, error) {
	if stub.preflight != nil {
		return stub.preflight(ctx, candidate)
	}
	return Baseline{Revision: "baseline-a", Available: true}, nil
}

func (stub adapterStub) Start(ctx context.Context, candidate Candidate, operationID, revision string) (Observation, error) {
	return stub.start(ctx, candidate, operationID, revision)
}

func (stub adapterStub) Inspect(ctx context.Context, operationID string) (Observation, error) {
	return stub.inspect(ctx, operationID)
}

func (stub adapterStub) Stop(ctx context.Context, operationID, resourceID string) (Observation, error) {
	return stub.stop(ctx, operationID, resourceID)
}

func confirmedPlan(t *testing.T, c *Controller) Confirmation {
	t.Helper()
	plan, err := c.Prepare(context.Background(), "winrt")
	if err != nil {
		t.Fatal(err)
	}
	return Confirmation{PlanID: plan.ID, Candidate: plan.Candidate}
}

func TestLifecycleBindsConfirmationAndStopsOnlyOwnedInstance(t *testing.T) {
	ctx := context.Background()
	var operation string
	var preflights, starts, inspections, stops int
	back := adapterStub{
		preflight: func(_ context.Context, candidate Candidate) (Baseline, error) {
			preflights++
			if candidate != "winrt" {
				t.Fatalf("unexpected preflight candidate %q", candidate)
			}
			return Baseline{Revision: "verified", Available: true}, nil
		},
		start: func(_ context.Context, candidate Candidate, id, revision string) (Observation, error) {
			starts++
			operation = id
			if candidate != "winrt" || revision != "verified" || id == "" {
				t.Fatalf("unexpected start arguments %q %q %q", candidate, id, revision)
			}
			return Observation{Presence: Owned, ResourceID: "instance-a"}, nil
		},
		inspect: func(_ context.Context, id string) (Observation, error) {
			inspections++
			if id != operation {
				t.Fatalf("inspect operation = %q; want %q", id, operation)
			}
			return Observation{Presence: Owned, ResourceID: "instance-a"}, nil
		},
		stop: func(_ context.Context, id, resource string) (Observation, error) {
			stops++
			if id != operation || resource != "instance-a" {
				t.Fatalf("incorrect stop target %q %q", id, resource)
			}
			return Observation{Presence: Absent}, nil
		},
	}
	c := New(back, Options{})
	if _, err := c.Prepare(ctx, " "); !errors.Is(err, ErrCandidateRequired) {
		t.Fatalf("blank candidate error = %v", err)
	}
	confirmation := confirmedPlan(t, c)
	if err := c.Start(ctx, Confirmation{PlanID: confirmation.PlanID, Candidate: "ics"}); !errors.Is(err, ErrConfirmation) {
		t.Fatalf("candidate substitution error = %v", err)
	}
	if err := c.Start(ctx, Confirmation{PlanID: "wrong", Candidate: confirmation.Candidate}); !errors.Is(err, ErrConfirmation) {
		t.Fatalf("incorrect token error = %v", err)
	}
	if preflights != 1 || c.Status().Phase != Planned {
		t.Fatalf("unexpected state after bad confirmation: %+v", c.Status())
	}
	if err := c.Start(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	if starts != 1 || preflights != 2 || operation != confirmation.PlanID ||
		c.Status() != (Status{Phase: Running, Candidate: "winrt", ResourceID: "instance-a"}) {
		t.Fatalf("unexpected start state: %+v", c.Status())
	}
	if err := c.Start(ctx, confirmation); !errors.Is(err, ErrInvalidPhase) {
		t.Fatalf("confirmation replay error = %v", err)
	}
	for range 2 {
		if err := c.Stop(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if inspections != 1 || stops != 1 || c.Status() != (Status{Phase: Idle}) {
		t.Fatalf("stop was not idempotent: inspected %d, stopped %d, state %+v", inspections, stops, c.Status())
	}
}

func TestStartRejectsExpiredAndChangedBaselines(t *testing.T) {
	for _, test := range []struct {
		name             string
		expireBefore     bool
		expireDuring     bool
		changeBaseline   bool
		wantPreflightRun int
	}{
		{name: "expired before confirmation", expireBefore: true, wantPreflightRun: 1},
		{name: "expires during fresh check", expireDuring: true, wantPreflightRun: 2},
		{name: "changed during fresh check", changeBaseline: true, wantPreflightRun: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			now := time.Unix(1000, 0)
			checks := 0
			c := New(adapterStub{preflight: func(context.Context, Candidate) (Baseline, error) {
				checks++
				if checks == 2 && test.expireDuring {
					now = now.Add(time.Second)
				}
				if checks == 2 && test.changeBaseline {
					return Baseline{Revision: "changed", Available: true}, nil
				}
				return Baseline{Revision: "stable", Available: true}, nil
			}}, Options{PlanTTL: time.Second})
			c.now = func() time.Time { return now }
			confirmation := confirmedPlan(t, c)
			if test.expireBefore {
				now = now.Add(time.Second)
			}
			if err := c.Start(context.Background(), confirmation); !errors.Is(err, ErrPlanStale) {
				t.Fatalf("stale plan error = %v", err)
			}
			if c.Status().Phase != Idle || checks != test.wantPreflightRun {
				t.Fatalf("stale plan state = %+v; preflights = %d", c.Status(), checks)
			}
		})
	}
}

func TestReplacingOrStoppingPlanInvalidatesConfirmation(t *testing.T) {
	ctx := context.Background()
	c := New(adapterStub{}, Options{})
	old := confirmedPlan(t, c)
	newConfirmation := confirmedPlan(t, c)
	if old.PlanID == newConfirmation.PlanID {
		t.Fatal("fresh plan reused the old ID")
	}
	if err := c.Start(ctx, old); !errors.Is(err, ErrConfirmation) {
		t.Fatalf("stale confirmation error = %v", err)
	}
	if err := c.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Start(ctx, newConfirmation); !errors.Is(err, ErrInvalidPhase) {
		t.Fatalf("cancelled plan error = %v", err)
	}
}

func TestFailedOwnedStartRollsBackDespiteCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var operation string
	stops := 0
	back := adapterStub{
		start: func(_ context.Context, _ Candidate, id, _ string) (Observation, error) {
			operation = id
			cancel()
			return Observation{Presence: Owned, ResourceID: "created"}, errors.New("PRIVATE_PROVIDER_TEXT")
		},
		inspect: func(ctx context.Context, id string) (Observation, error) {
			if ctx.Err() != nil || id != operation {
				t.Fatalf("rollback inspection has wrong context or operation: %v %q", ctx.Err(), id)
			}
			return Observation{Presence: Owned, ResourceID: "created"}, nil
		},
		stop: func(ctx context.Context, id, resource string) (Observation, error) {
			stops++
			if _, ok := ctx.Deadline(); ctx.Err() != nil || !ok || id != operation || resource != "created" {
				t.Fatal("rollback requires a fresh deadline and the original instance")
			}
			return Observation{Presence: Absent}, nil
		},
	}
	c := New(back, Options{})
	err := c.Start(ctx, confirmedPlan(t, c))
	if !errors.Is(err, ErrStartFailed) || !errors.Is(err, context.Canceled) ||
		strings.Contains(err.Error(), "PRIVATE_PROVIDER_TEXT") || stops != 1 || c.Status().Phase != Idle {
		t.Fatalf("rollback outcome error=%v stops=%d state=%+v", err, stops, c.Status())
	}
}

func TestRollbackAndStopRejectDifferentInstance(t *testing.T) {
	ctx := context.Background()
	back := adapterStub{
		start: func(context.Context, Candidate, string, string) (Observation, error) {
			return Observation{Presence: Owned, ResourceID: "original"}, errors.New("partial start")
		},
		inspect: func(context.Context, string) (Observation, error) {
			return Observation{Presence: Owned, ResourceID: "different"}, nil
		},
	}
	c := New(back, Options{})
	err := c.Start(ctx, confirmedPlan(t, c))
	if !errors.Is(err, ErrStartFailed) || !errors.Is(err, ErrOutcomeUnknown) ||
		c.Status() != (Status{Phase: UnknownOutcome, Candidate: "winrt", ResourceID: "original"}) {
		t.Fatalf("unsafe rollback was not held: %v %+v", err, c.Status())
	}
	if err := c.Stop(ctx); !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("unexpected retry result = %v", err)
	}
	if err := c.Reconcile(ctx); !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("different instance accepted during reconciliation: %v", err)
	}
}

func TestUnknownStartRequiresReadOnlyReconciliation(t *testing.T) {
	ctx := context.Background()
	inspections, stops := 0, 0
	var operation string
	back := adapterStub{
		start: func(_ context.Context, _ Candidate, id, _ string) (Observation, error) {
			operation = id
			return Observation{}, errors.New("lost result")
		},
		inspect: func(_ context.Context, id string) (Observation, error) {
			inspections++
			if id != operation {
				t.Fatalf("wrong operation inspected: %q", id)
			}
			if inspections == 1 {
				return Observation{Presence: Foreign}, nil
			}
			return Observation{Presence: Owned, ResourceID: "recovered"}, nil
		},
		stop: func(_ context.Context, id, resource string) (Observation, error) {
			stops++
			if id != operation || resource != "recovered" {
				t.Fatal("stop targeted something other than the proven resource")
			}
			return Observation{Presence: Absent}, nil
		},
	}
	c := New(back, Options{})
	if err := c.Start(ctx, confirmedPlan(t, c)); !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("unknown start error = %v", err)
	}
	if err := c.Stop(ctx); !errors.Is(err, ErrOutcomeUnknown) || inspections != 0 || stops != 0 {
		t.Fatalf("stop attempted recovery without known ownership: %v", err)
	}
	if _, err := c.Prepare(ctx, "ics"); !errors.Is(err, ErrInvalidPhase) {
		t.Fatalf("new session allowed before reconciliation: %v", err)
	}
	if err := c.Reconcile(ctx); !errors.Is(err, ErrOutcomeUnknown) || c.Status().Phase != UnknownOutcome {
		t.Fatalf("foreign resource accepted: %v %+v", err, c.Status())
	}
	if err := c.Reconcile(ctx); err != nil || c.Status().Phase != Running || stops != 0 {
		t.Fatalf("ownership recovery changed resources: %v %+v", err, c.Status())
	}
	if err := c.Stop(ctx); err != nil || inspections != 3 || stops != 1 || c.Status().Phase != Idle {
		t.Fatalf("unexpected stop after recovery: %v %+v", err, c.Status())
	}
}

func TestRetryRechecksOwnershipAndTreatsVerifiedAbsenceAsStopped(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct {
		name       string
		retryCheck Observation
		wantStops  int
	}{
		{"owned retry", Observation{Presence: Owned, ResourceID: "same"}, 2},
		{"already absent", Observation{Presence: Absent}, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			stops, inspections := 0, 0
			c := New(adapterStub{
				start: func(context.Context, Candidate, string, string) (Observation, error) {
					return Observation{Presence: Owned, ResourceID: "same"}, nil
				},
				inspect: func(context.Context, string) (Observation, error) {
					inspections++
					if inspections == 1 {
						return Observation{Presence: Owned, ResourceID: "same"}, nil
					}
					return test.retryCheck, nil
				},
				stop: func(_ context.Context, _, resource string) (Observation, error) {
					stops++
					if resource != "same" {
						t.Fatalf("stop targeted different resource %q", resource)
					}
					if stops == 1 {
						return Observation{}, nil
					}
					return Observation{Presence: Absent}, nil
				},
			}, Options{})
			if err := c.Start(ctx, confirmedPlan(t, c)); err != nil {
				t.Fatal(err)
			}
			if err := c.Stop(ctx); !errors.Is(err, ErrOutcomeUnknown) || c.Status().Phase != UnknownOutcome {
				t.Fatalf("uncertain stop result = %v, %+v", err, c.Status())
			}
			if err := c.Stop(ctx); err != nil || inspections != 2 || stops != test.wantStops || c.Status().Phase != Idle {
				t.Fatalf("incorrect retry: err=%v inspections=%d stops=%d state=%+v", err, inspections, stops, c.Status())
			}
		})
	}
}

func TestActionDeadlineSurfacesUnknownAndStateIsVisibleDuringStart(t *testing.T) {
	ctx := context.Background()
	started := make(chan struct{})
	c := New(adapterStub{
		start: func(ctx context.Context, _ Candidate, _, _ string) (Observation, error) {
			close(started)
			<-ctx.Done()
			return Observation{}, ctx.Err()
		},
	}, Options{ActionTimeout: 2 * time.Second})
	confirmation := confirmedPlan(t, c)
	result := make(chan error, 1)
	go func() { result <- c.Start(ctx, confirmation) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("start did not reach adapter")
	}
	if c.Status().Phase != Starting {
		t.Fatalf("state during start = %+v", c.Status())
	}
	if err := c.Stop(ctx); !errors.Is(err, ErrBusy) {
		t.Fatalf("concurrent stop error = %v", err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, ErrOutcomeUnknown) ||
			c.Status().Phase != UnknownOutcome {
			t.Fatalf("timeout state = %+v, err = %v", c.Status(), err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("adapter deadline did not end start")
	}
}
