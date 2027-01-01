# Alarm scheduling engine (proposed)

This package provides a standalone alarm model and scheduler, including one-off and weekly rules, time zones and DST handling, persistent state, snooze, cached tones, and a provider interface for robot playback. It includes an HTTP handler and multi-robot voice command parser.

## Recent additions

- **Per-robot and multi-robot alarms**: Alarms and individual rules support explicit target robot lists (`robots`), per-robot ring volumes (`robot_volumes`), synchronized vs independent dismissal (`independent_dismiss`), `{robot}` message expansion, per-robot pause/nickname settings (`POST /api/alarms/robot_meta`), filtered alarm lists (`?robot=<esn>`), and multi-bot voice commands (target another robot or all enrolled robots, pause/resume/list per robot).
- **Scheduler and store optimizations**: Early-exit `NextFire` computation without enumerating a full-year candidate slice on every tick, cached `time.Location` lookups, delta-bounded missed-fire window scans tied to store config revisions (`config_rev`), monotonic-bounded persistence/rollback on write failure, and an in-memory WAV/PCM tone cache.

This is a standalone building block. It is not wired into wire-pod's startup, voice pipeline, robot SDK, or web UI by this change.

Run `go test -race ./pkg/wirepod/alarms` from the `chipper` directory.
