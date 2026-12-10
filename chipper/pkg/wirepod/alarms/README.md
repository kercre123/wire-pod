# Alarm scheduling engine (proposed)

This package provides a standalone alarm model and scheduler, including one-off and weekly rules, time zones and DST handling, persistent state, snooze, tones, and a provider interface for robot playback. It includes an HTTP handler and voice command parser.

This is an initial building block. It is not wired into wire-pod's startup, voice pipeline, robot SDK, or web UI by this change. A production integration needs a robot provider, appropriate access controls and mode handling, and physical-device testing. The persistence and clock-step tradeoffs also need review.

Run `go test -race ./pkg/wirepod/alarms` from the `chipper` directory.
