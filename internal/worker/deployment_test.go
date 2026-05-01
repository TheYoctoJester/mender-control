//go:build test || integration

package worker

import (
	"testing"
	"time"

	"github.com/TheYoctoJester/mender-control/internal/domain/deployment"
	"github.com/TheYoctoJester/mender-control/internal/mender"
)

func TestMapStats_ZeroTotalRespectsCallerCount(t *testing.T) {
	got := mapStats(mender.MenderDeploymentStatsResponse{Pending: 3, Success: 2}, 5)
	if got.Total != 5 || got.Pending != 3 || got.Success != 2 {
		t.Errorf("got %+v, want Total=5 Pending=3 Success=2", got)
	}
}

func TestPickNextPoll_ChangedReturnsBaseInterval(t *testing.T) {
	chunk := deployment.MenderDeployment{ConsecutiveUnchangedPolls: 7}
	got := pickNextPoll(chunk, true)
	delta := time.Until(got)
	// We expect something within a small jitter of DefaultPollBaseInterval.
	if delta < deployment.DefaultPollBaseInterval-time.Second ||
		delta > deployment.DefaultPollBaseInterval+time.Second {
		t.Errorf("delta = %v, want ~%v", delta, deployment.DefaultPollBaseInterval)
	}
}

func TestPickNextPoll_BelowThresholdStaysAtBase(t *testing.T) {
	chunk := deployment.MenderDeployment{ConsecutiveUnchangedPolls: deployment.UnchangedPollsBeforeBack - 1}
	got := pickNextPoll(chunk, false)
	delta := time.Until(got)
	if delta < deployment.DefaultPollBaseInterval-time.Second ||
		delta > deployment.DefaultPollBaseInterval+time.Second {
		t.Errorf("delta = %v, want ~%v", delta, deployment.DefaultPollBaseInterval)
	}
}

func TestPickNextPoll_BackoffDoublesPastThreshold(t *testing.T) {
	// One step past threshold doubles the base.
	chunk := deployment.MenderDeployment{ConsecutiveUnchangedPolls: deployment.UnchangedPollsBeforeBack}
	got := pickNextPoll(chunk, false)
	delta := time.Until(got)
	want := 2 * deployment.DefaultPollBaseInterval
	if delta < want-time.Second || delta > want+time.Second {
		t.Errorf("delta = %v, want ~%v", delta, want)
	}
}

func TestPickNextPoll_BackoffCapsAtMax(t *testing.T) {
	chunk := deployment.MenderDeployment{ConsecutiveUnchangedPolls: 64}
	got := pickNextPoll(chunk, false)
	delta := time.Until(got)
	if delta < deployment.MaxPollInterval-time.Second ||
		delta > deployment.MaxPollInterval+time.Second {
		t.Errorf("delta = %v, want ~%v (cap)", delta, deployment.MaxPollInterval)
	}
}
