package macro

import (
	"errors"

	"deck/internal/model"
	"deck/internal/platform"
)

const volumeStep = 6

var errUnknownOp = errors.New("unknown system operation")

// System carries out a system operation. value is used by mic.mute only; nil
// toggles.
func System(p platform.Platform, op string, value *bool) error {
	if op == model.OpLock {
		return p.Lock()
	}
	if op == model.OpMicMute && value != nil {
		return p.SetMicMuted(*value)
	}
	switch op {
	case model.OpMediaPlay, model.OpMediaNext, model.OpMediaBack:
		return p.SendMedia(op)
	case model.OpVolumeUp, model.OpVolumeDown, model.OpVolumeMute, model.OpMicMute:
	default:
		return errUnknownOp
	}
	audio, err := p.Audio()
	if err != nil {
		return err
	}
	switch op {
	case model.OpVolumeUp:
		return p.SetVolume(min(audio.Volume+volumeStep, 100))
	case model.OpVolumeDown:
		return p.SetVolume(max(audio.Volume-volumeStep, 0))
	case model.OpVolumeMute:
		return p.SetMuted(!audio.Muted)
	}
	return p.SetMicMuted(!audio.MicMuted)
}
