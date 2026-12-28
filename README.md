# Roborock for YaJarvis (development preview)
Native plugin for YaJarvis 0.11+ (ARM64 and ARMv7). Runs directly on the speaker and talks to the Roborock cloud using the pinned Apache-2.0 go-roborock SDK. No Home Assistant, server, or local-network access required. The protocol is unofficial and can change.
 
## Setup
1. Install the matching ZIP through Settings → Plugins → Plugin from file.
2. Open “Аккаунт Roborock”. If not connected, sign in using a one-time email verification code; if already connected, check the connection or explicitly disconnect. Disconnect removes the local session only, preserving room preferences. The account session is saved locally in the plugin data directory, not included in logs or releases.
3. Check account connection and discover robots. Open “Дать имя пылесосу” to change the voice name; open “Комнаты и разрешения уборки” to select a robot and room, set an alias or explicitly allow/block cleaning. Names come from the active Roborock map; do not guess unnamed rooms. The original maps are unchanged. No JSON entry is needed. All rooms are allowed by default; exclusions can be toggled individually. Full-map cleaning is blocked when a robot has excluded rooms; explicitly request the allowed rooms instead. Existing access lists are preserved during migration.
4. Enable “Разрешить управление пылесосами” after verifying the account and rooms. Use the assistant to ask for a single or ordered multi-step plan, or inspect the plan status.

## Safety and compatibility
Preview supports V1 robot vacuums only. Read-only account discovery, map and status have been tested on S7 MaxV and Qrevo Curv (ARM64 runtime). Physical S7 dry cleaning, Qrevo mop preparation/actual segment cleaning and cancellation/return-to-dock have been observed; successful complete sequential cleaning is still pending before public release. Active-map room IDs must be explicit. The queue rejects ambiguous, invalid or stale IDs, checks mode/status, and waits for a fresh success record plus docking. It never retries an uncertain start and does not auto-resume after restart. Cancelling a queue prevents further steps but does not itself stop the robot; ask for return to dock if required.
 
## Development
Run `go test ./...` and `go vet ./...`. Build with CGO_ENABLED=0 GOOS=linux GOARCH=arm64 or GOARCH=arm GOARM=7. The native host framing protocol is API 1. Package plugin.json, icon.svg, the matching binary named roborock-control, and dependency LICENSE/NOTICE. The manifest arch must match the speaker. No account data, private aliases, job records, or device identifiers in release archives.
 
This development preview is not published. Public release requires successful actual-device testing and a license decision.
