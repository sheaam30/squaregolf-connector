package gspro

import (
	"log"
	"time"

	"github.com/brentyates/squaregolf-connector/internal/core"
)

func (g *Integration) registerStateListeners() {
	g.stateManager.RegisterBallReadyCallback(g.onBallReadyChanged)
	g.stateManager.RegisterLastBallMetricsCallback(g.onLastBallMetricsChanged)
	g.stateManager.RegisterLastClubMetricsCallback(g.onLastClubMetricsChanged)
	g.stateManager.RegisterConnectionStatusCallback(g.onConnectionStatusChanged)
	g.stateManager.RegisterLaunchMonitorStatusCallback(g.onLaunchMonitorStatusChanged)
}

// sendBallReadyStatus sends the current ball ready state to GSPro.
// Called explicitly when GSPro connects so it always gets the current state,
// since onBallReadyChanged only fires on changes.
func (g *Integration) sendBallReadyStatus(ready bool) {
	if !g.Base.Connected || g.Base.Socket == nil {
		return
	}
	log.Printf("[GSPro] Sending ball ready status: ready=%v", ready)
	msg := ShotData{
		DeviceID:   "CustomLaunchMonitor",
		Units:      "Yards",
		APIversion: "1",
		ShotNumber: g.lastShotNumber,
		ShotDataOptions: ShotOptions{
			ContainsBallData:          false,
			ContainsClubData:          false,
			LaunchMonitorIsReady:      ready,
			LaunchMonitorBallDetected: ready,
		},
	}
	if err := g.sendData(msg); err != nil {
		log.Printf("[GSPro] Error sending ball ready status: %v", err)
	}
}

func (g *Integration) onLaunchMonitorStatusChanged(oldValue, newValue core.LaunchMonitorStatus) {
	// The Home device goes Shot→Idle without sending Done, so re-arm on either.
	shouldRearm := newValue == core.LaunchMonitorStatusDone ||
		(newValue == core.LaunchMonitorStatusIdle && oldValue == core.LaunchMonitorStatusShot)
	if !shouldRearm {
		return
	}
	if !g.Base.Connected {
		return
	}
	go func() {
		time.Sleep(1 * time.Second)
		if err := g.launchMonitor.ActivateBallDetection(); err != nil {
			log.Printf("[GSPro] Failed to re-arm ball detection after shot: %v", err)
		}
	}()
}

func (g *Integration) onConnectionStatusChanged(oldValue, newValue core.ConnectionStatus) {
	if newValue != core.ConnectionStatusConnected {
		return
	}
	if g.stateManager.GetGSProStatus() != core.GSProStatusConnected {
		return
	}
	if err := g.launchMonitor.ActivateBallDetection(); err != nil {
		log.Printf("[GSPro] Failed to activate ball detection on device connect: %v", err)
	}
	// Ball may already be placed — send current state since onBallReadyChanged only fires on changes
	g.sendBallReadyStatus(g.stateManager.GetBallReady())
}

func (g *Integration) onBallReadyChanged(oldValue, newValue bool) {
	if oldValue == newValue {
		return
	}
	g.sendBallReadyStatus(newValue)
}

func (g *Integration) onLastBallMetricsChanged(oldValue, newValue *core.BallMetrics) {
	if oldValue == newValue {
		return
	}

	if !g.Base.Connected || g.Base.Socket == nil {
		return
	}

	if newValue == nil {
		return
	}

	gsproShotData := g.convertToGSProShotFormat(*newValue, true)
	if err := g.sendData(gsproShotData); err != nil {
		log.Printf("[GSPro] Error sending shot data to GSPro: %v", err)
	}

	// Re-arm fallback: if GSPro doesn't confirm and device doesn't send StatusDone/Idle,
	// activate ball detection again after a delay.
	go func() {
		time.Sleep(3 * time.Second)
		if g.Base.Connected {
			if err := g.launchMonitor.ActivateBallDetection(); err != nil {
				log.Printf("[GSPro] Failed to re-arm after shot (fallback): %v", err)
			}
		}
	}()
}

func (g *Integration) onLastClubMetricsChanged(oldValue, newValue *core.ClubMetrics) {
	if oldValue == newValue {
		return
	}

	if !g.Base.Connected || g.Base.Socket == nil {
		return
	}

	if newValue == nil {
		zeroedClubData := &ClubData{
			Speed:                0,
			AngleOfAttack:        0,
			FaceToTarget:         0,
			Lie:                  0,
			Loft:                 0,
			Path:                 0,
			SpeedAtImpact:        0,
			VerticalFaceImpact:   0,
			HorizontalFaceImpact: 0,
			ClosureRate:          0,
		}

		gsproShotData := g.convertToGSProShotFormat(core.BallMetrics{}, false)
		gsproShotData.ShotDataOptions.ContainsBallData = false
		gsproShotData.ShotDataOptions.ContainsClubData = true
		gsproShotData.ClubData = zeroedClubData
		if err := g.sendData(gsproShotData); err != nil {
			log.Printf("Error sending zeroed club data to GSPro: %v", err)
		}
		return
	}

	gsproShotData := g.convertToGSProShotFormat(core.BallMetrics{}, false)
	gsproShotData.ShotDataOptions.ContainsBallData = false
	gsproShotData.ShotDataOptions.ContainsClubData = true
	gsproShotData.ClubData = g.convertClubDataToGSPro(*newValue)
	if err := g.sendData(gsproShotData); err != nil {
		log.Printf("Error sending club data to GSPro: %v", err)
	}
}
