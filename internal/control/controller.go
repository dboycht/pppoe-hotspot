package control

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"sync"
	"time"
)

type Candidate string

type Phase string

const (
	Idle           Phase = "idle"
	Planned        Phase = "planned"
	Starting       Phase = "starting"
	Running        Phase = "running"
	Stopping       Phase = "stopping"
	UnknownOutcome Phase = "unknown_outcome"
)

type Presence uint8

const (
	Unknown Presence = iota
	Absent
	Owned
	Foreign
)

// Baseline describes fresh adapter evidence. Revision binds the complete
// preconditions needed to start the selected candidate.
type Baseline struct {
	Revision  string
	Available bool
}

// Observation applies to the supplied operation ID. Absent means the
// operation is settled and its resource is absent. Owned requires a
// process-local opaque identifier for the specific instance.
type Observation struct {
	Presence   Presence
	ResourceID string
}

// Adapter honors context deadlines and selects only the supplied candidate.
// Preflight and Inspect are read-only. Start verifies expectedRevision
// before applying changes. Stop verifies that both IDs still identify the
// owned instance immediately before changing it.
// A mutation may return a definitive observation with an error if it verified
// the effect independently. An unverified or still pending effect is Unknown.
type Adapter interface {
	Preflight(ctx context.Context, candidate Candidate) (Baseline, error)
	Start(ctx context.Context, candidate Candidate, operationID, expectedRevision string) (Observation, error)
	Inspect(ctx context.Context, operationID string) (Observation, error)
	Stop(ctx context.Context, operationID, resourceID string) (Observation, error)
}

type Options struct {
	PlanTTL       time.Duration
	ProbeTimeout  time.Duration
	ActionTimeout time.Duration
}

type Plan struct {
	ID        string
	Candidate Candidate
	ExpiresAt time.Time
}

type Confirmation struct {
	PlanID    string
	Candidate Candidate
}

type Status struct {
	Phase      Phase
	Candidate  Candidate
	ResourceID string
}

var (
	ErrBusy              = errors.New("another operation is in progress")
	ErrInvalidPhase      = errors.New("the current phase does not allow this operation")
	ErrCandidateRequired = errors.New("select a candidate explicitly")
	ErrConfirmation      = errors.New("confirmation must match the current plan and candidate")
	ErrPlanStale         = errors.New("prepare a fresh plan")
	ErrPreflight         = errors.New("the candidate could not be verified as available")
	ErrStartFailed       = errors.New("hotspot start failed")
	ErrStopFailed        = errors.New("hotspot stop failed")
	ErrOutcomeUnknown    = errors.New("verify the operation outcome before continuing")
)

type Controller struct {
	adapter Adapter
	options Options
	now     func() time.Time

	actions   sync.Mutex
	plan      Plan
	revision  string
	operation string

	statusMu sync.RWMutex
	status   Status
}

func New(adapter Adapter, options Options) *Controller {
	if options.PlanTTL <= 0 {
		options.PlanTTL = 30 * time.Second
	}
	if options.ProbeTimeout <= 0 {
		options.ProbeTimeout = 10 * time.Second
	}
	if options.ActionTimeout <= 0 {
		options.ActionTimeout = 20 * time.Second
	}
	return &Controller{adapter: adapter, options: options, now: time.Now, status: Status{Phase: Idle}}
}

func (c *Controller) Status() Status {
	c.statusMu.RLock()
	defer c.statusMu.RUnlock()
	return c.status
}

func (c *Controller) setStatus(phase Phase, candidate Candidate, resource string) {
	c.statusMu.Lock()
	c.status = Status{Phase: phase, Candidate: candidate, ResourceID: resource}
	c.statusMu.Unlock()
}

func (c *Controller) idle() {
	c.plan = Plan{}
	c.revision = ""
	c.operation = ""
	c.setStatus(Idle, "", "")
}

func (c *Controller) Prepare(ctx context.Context, candidate Candidate) (Plan, error) {
	if !c.actions.TryLock() {
		return Plan{}, ErrBusy
	}
	defer c.actions.Unlock()
	phase := c.Status().Phase
	if phase != Idle && phase != Planned {
		return Plan{}, ErrInvalidPhase
	}
	if strings.TrimSpace(string(candidate)) == "" {
		return Plan{}, ErrCandidateRequired
	}
	c.idle()
	baseline, err := c.preflight(ctx, candidate)
	if err != nil {
		return Plan{}, err
	}
	c.plan = Plan{ID: rand.Text(), Candidate: candidate, ExpiresAt: c.now().Add(c.options.PlanTTL)}
	c.revision = baseline.Revision
	c.setStatus(Planned, candidate, "")
	return c.plan, nil
}

func (c *Controller) Start(ctx context.Context, confirmation Confirmation) error {
	if !c.actions.TryLock() {
		return ErrBusy
	}
	defer c.actions.Unlock()
	if c.Status().Phase != Planned {
		return ErrInvalidPhase
	}
	plan, revision := c.plan, c.revision
	if confirmation.PlanID != plan.ID || confirmation.Candidate != plan.Candidate {
		return ErrConfirmation
	}
	if !c.now().Before(plan.ExpiresAt) {
		c.idle()
		return ErrPlanStale
	}

	c.plan = Plan{}
	c.revision = ""
	c.setStatus(Starting, plan.Candidate, "")
	baseline, err := c.preflight(ctx, plan.Candidate)
	if err != nil || baseline.Revision != revision || !c.now().Before(plan.ExpiresAt) {
		c.idle()
		return errors.Join(ErrPlanStale, err)
	}
	if err := ctx.Err(); err != nil {
		c.idle()
		return errors.Join(ErrStartFailed, err)
	}

	c.operation = plan.ID
	actionCtx, cancel := context.WithTimeout(ctx, c.options.ActionTimeout)
	observation, err := c.adapter.Start(actionCtx, plan.Candidate, c.operation, revision)
	failure := safeFailure(actionCtx, err, ErrStartFailed)
	cancel()
	switch {
	case observation.Presence == Owned && observation.ResourceID != "":
		c.setStatus(Running, plan.Candidate, observation.ResourceID)
		if failure == nil {
			return nil
		}
		rollback := c.stopKnown(context.WithoutCancel(ctx), c.Status())
		return errors.Join(failure, rollback)
	case observation.Presence == Absent && observation.ResourceID == "":
		c.idle()
		if failure != nil {
			return failure
		}
		return ErrStartFailed
	default:
		c.setStatus(UnknownOutcome, plan.Candidate, "")
		return errors.Join(ErrOutcomeUnknown, failure)
	}
}

func (c *Controller) Stop(ctx context.Context) error {
	if !c.actions.TryLock() {
		return ErrBusy
	}
	defer c.actions.Unlock()
	status := c.Status()
	switch status.Phase {
	case Idle, Planned:
		c.idle()
		return nil
	case Running, UnknownOutcome:
		if status.ResourceID == "" {
			return ErrOutcomeUnknown
		}
		return c.stopKnown(ctx, status)
	default:
		return ErrInvalidPhase
	}
}

// Reconcile checks the original operation without altering the adapter.
func (c *Controller) Reconcile(ctx context.Context) error {
	if !c.actions.TryLock() {
		return ErrBusy
	}
	defer c.actions.Unlock()
	status := c.Status()
	switch status.Phase {
	case Idle:
		return nil
	case Running, UnknownOutcome:
		observation, err := c.inspect(ctx, status)
		if err == nil && observation.Presence == Owned {
			c.setStatus(Running, status.Candidate, observation.ResourceID)
		}
		return err
	default:
		return ErrInvalidPhase
	}
}

func (c *Controller) preflight(ctx context.Context, candidate Candidate) (Baseline, error) {
	if c.adapter == nil {
		return Baseline{}, ErrPreflight
	}
	probeCtx, cancel := context.WithTimeout(ctx, c.options.ProbeTimeout)
	defer cancel()
	if err := probeCtx.Err(); err != nil {
		return Baseline{}, errors.Join(ErrPreflight, err)
	}
	baseline, err := c.adapter.Preflight(probeCtx, candidate)
	if failure := safeFailure(probeCtx, err, ErrPreflight); failure != nil {
		return Baseline{}, failure
	}
	if !baseline.Available || strings.TrimSpace(baseline.Revision) == "" {
		return Baseline{}, ErrPreflight
	}
	return baseline, nil
}

func (c *Controller) inspect(ctx context.Context, status Status) (Observation, error) {
	probeCtx, cancel := context.WithTimeout(ctx, c.options.ProbeTimeout)
	defer cancel()
	var observation Observation
	var err error
	if probeCtx.Err() == nil {
		observation, err = c.adapter.Inspect(probeCtx, c.operation)
	}
	failure := safeFailure(probeCtx, err, ErrOutcomeUnknown)
	if failure == nil {
		switch {
		case observation.Presence == Absent && observation.ResourceID == "":
			c.idle()
			return observation, nil
		case observation.Presence == Owned && observation.ResourceID != "" &&
			(status.ResourceID == "" || observation.ResourceID == status.ResourceID):
			return observation, nil
		}
		failure = ErrOutcomeUnknown
	}
	c.setStatus(UnknownOutcome, status.Candidate, status.ResourceID)
	return Observation{}, failure
}

func (c *Controller) stopKnown(ctx context.Context, status Status) error {
	if err := ctx.Err(); err != nil {
		return errors.Join(ErrStopFailed, err)
	}
	c.setStatus(Stopping, status.Candidate, status.ResourceID)
	observation, err := c.inspect(ctx, status)
	if err != nil || observation.Presence == Absent {
		return err
	}

	actionCtx, cancel := context.WithTimeout(ctx, c.options.ActionTimeout)
	defer cancel()
	if err := actionCtx.Err(); err != nil {
		c.setStatus(Running, status.Candidate, status.ResourceID)
		return errors.Join(ErrStopFailed, err)
	}
	observation, err = c.adapter.Stop(actionCtx, c.operation, status.ResourceID)
	failure := safeFailure(actionCtx, err, ErrStopFailed)
	switch {
	case observation.Presence == Absent && observation.ResourceID == "":
		c.idle()
		return failure
	case observation.Presence == Owned && observation.ResourceID == status.ResourceID:
		c.setStatus(Running, status.Candidate, status.ResourceID)
		if failure != nil {
			return failure
		}
		return ErrStopFailed
	default:
		c.setStatus(UnknownOutcome, status.Candidate, status.ResourceID)
		return errors.Join(ErrOutcomeUnknown, failure)
	}
}

func safeFailure(ctx context.Context, adapterErr, operationErr error) error {
	if err := ctx.Err(); err != nil {
		return errors.Join(operationErr, err)
	}
	if adapterErr != nil {
		return operationErr
	}
	return nil
}
