package agent

import (
	"context"
	"slices"
	"testing"
	"time"

	agentdocker "github.com/OrcaCD/orca-cd/internal/agent/docker"
	"github.com/OrcaCD/orca-cd/internal/agent/selfupdate"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
)

func setSelfUpdater(t *testing.T, manager *selfupdate.Manager) {
	t.Helper()
	selfUpdater.Store(manager)
	t.Cleanup(func() { selfUpdater.Store(nil) })
}

func TestSendAgentInfo_ReportsSelfUpdateCapability(t *testing.T) {
	setSelfUpdater(t, selfupdate.NewManager(selfupdate.Config{
		ReadFile: func(string) ([]byte, error) { return nil, nil },
	}))
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}

	sendAgentInfo(sender, stubDockerState{ready: true})

	info := receiveAgentInfo(t, sender)
	if !slices.Contains(info.Capabilities, selfupdate.CapabilitySelfUpdate) {
		t.Errorf("capabilities = %v, want %q", info.Capabilities, selfupdate.CapabilitySelfUpdate)
	}
}

func TestSendAgentInfo_WithoutSelfUpdaterHasNoInstallation(t *testing.T) {
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}

	sendAgentInfo(sender, stubDockerState{ready: true})

	info := receiveAgentInfo(t, sender)
	if info.Installation != nil {
		t.Errorf("installation = %+v", info.Installation)
	}
	if slices.Contains(info.Capabilities, selfupdate.CapabilitySelfUpdate) {
		t.Errorf("capabilities = %v", info.Capabilities)
	}
}

func TestMaintenanceGateHoldsBackDeployments(t *testing.T) {
	maintenanceGate.Lock()
	released := false
	defer func() {
		if !released {
			maintenanceGate.Unlock()
		}
	}()

	deployer := &stubDeployer{reqCh: make(chan agentdocker.DeployRequest, 1)}
	done := make(chan struct{})
	go func() {
		executeDeployment(context.Background(), &stubSender{sent: make(chan *messages.ClientMessage, 4)}, deployer, &messages.DeployRequest{ApplicationId: "app-gate", RequestId: "r"})
		close(done)
	}()

	select {
	case <-deployer.reqCh:
		t.Fatal("a deployment ran during an update")
	case <-time.After(100 * time.Millisecond):
	}

	released = true
	maintenanceGate.Unlock()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the deployment did not run after the update")
	}
}

func TestMaintenanceGateHoldsBackRemovals(t *testing.T) {
	maintenanceGate.Lock()
	released := false
	defer func() {
		if !released {
			maintenanceGate.Unlock()
		}
	}()

	deployer := &stubDeployer{deleteCh: make(chan agentdocker.DeleteRequest, 1)}
	done := make(chan struct{})
	go func() {
		executeDelete(context.Background(), &stubSender{sent: make(chan *messages.ClientMessage, 4)}, deployer, &messages.DeleteRequest{ApplicationId: "app-gate-del", RequestId: "r"})
		close(done)
	}()

	select {
	case <-deployer.deleteCh:
		t.Fatal("a removal ran during an update")
	case <-time.After(100 * time.Millisecond):
	}

	released = true
	maintenanceGate.Unlock()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the removal did not run after the update")
	}
}
