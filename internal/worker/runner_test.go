//go:build test || integration

package worker

import (
	"testing"
	"time"

	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/mender"
)

func TestSetup_RejectsMissingDeps(t *testing.T) {
	tests := []struct {
		name string
		deps Deps
	}{
		{"no pool", Deps{
			SysConfig:    sysconfig.NewFake(),
			PATs:         mender.NewFakePATSecretStore(),
			Devices:      device.NewFake(),
			SyncInterval: time.Minute,
		}},
		{"no sysconfig", Deps{
			PATs:         mender.NewFakePATSecretStore(),
			Devices:      device.NewFake(),
			SyncInterval: time.Minute,
		}},
		{"zero interval", Deps{
			SysConfig: sysconfig.NewFake(),
			PATs:      mender.NewFakePATSecretStore(),
			Devices:   device.NewFake(),
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Setup(tc.deps)
			if err == nil {
				t.Fatalf("Setup with missing deps returned no error; got client %v", c)
			}
			if c != nil {
				t.Errorf("expected nil client on error, got %v", c)
			}
		})
	}
}
