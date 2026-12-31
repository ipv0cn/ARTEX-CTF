# Android targets (APK workflow)

ARTEX covers an Android app as a task against an APK artifact. The shipped skills
`android-surface` and `android-device`, the deterministic extractor `artex-android-surface`
and the ingest tool `ingest_android_surface` turn the APK into a tested surface: static facts
first, device evidence second. Nothing executes the package's code, and the extractor makes no
network connections, so the static half of the workflow is fully reproducible offline.

> The former `android_apk` coverage profile, the coverage ledger/frontier cells and
> `record_coverage` were removed with the coverage suite in `fd4da760`. Tasks use the normal
> `goal` or `ctf` mode and the asset graph plus facts/findings; findings still need bound
> evidence (traffic, replay or command output).

## Static surface: artex-android-surface

`artex-android-surface` reads one APK and writes a versioned JSON document (`artex.android_surface.v1`). It never executes code from the package and makes no network connections. It accepts a single `.apk` or an archive of split APKs (`.apks`, `.xapk`, `.apkm`): it merges the members of the base package into one document and lists them under `splits.members`.

```sh
artex-android-surface -o android_surface.json ./app.apk
jq '{app, permissions, components, network_security_config, hosts}' android_surface.json
```

The document covers:

- `app`: package, versionName/versionCode, min/target SDK, debuggable, allowBackup, usesCleartextTraffic, testOnly, the network security config reference, shared_user_id, task_affinity and the backup attributes.
- `permissions` and `custom_permissions`: uses-permission entries, and the package's own `<permission>` declarations with their protection level and flags.
- `components`: activities, activity-aliases, services, receivers and providers with `exported` (explicit), `exported_effective` (the explicit `exported` attribute when present — an intent filter implies exported only when `exported` is absent), intent filters (actions, categories, data schemes/hosts/ports/paths), task_affinity and launch_mode, provider authorities and read/write permissions.
- `provider_paths` and `backup_rules`: the `res/xml` FileProvider paths and backup/data-extraction rules, with each entry's type, name, path and breadth.
- `meta_data`: application meta-data whose name looks like a key, identifier, endpoint or security switch. A credential-like value is a redacted preview with a SHA-256 fingerprint, never the raw value — but values shorter than eight characters and numeric values are not classified as credentials and are emitted unchanged, so inspect and mask metadata before copying it into notes or chat.
- `signing`: the signature schemes present (v1, v2, v3, v3.1), the signer certificates and debug-certificate detection. Presence only: no signature is verified.
- `frameworks`: flutter, react_native, cordova, capacitor, xamarin, unity and hermes bytecode, with the files that prove them — this chooses the artifact to review (a JavaScript bundle or `assets/www` rather than the DEX files, or `libapp.so` for Flutter).
- `network_security_config`: base and per-domain cleartext flags, user-CA trust, debug-overrides trust and certificate pins.
- `urls`, `hosts` (third-party SDK and analytics hosts tagged), `secrets` (redacted previews plus fingerprints), `native_libs` (paths, sizes, SHA-256) and `assets`.
- `code_anchors`: a read of the `classes*.dex` tables and method bodies that lists the methods calling the platform APIs behind `webview`, `weak_crypto`, `insecure_logging` and `insecure_storage`. An anchor is a place to look, not a finding; calls made by reflection, from native code or from a hybrid bundle are not seen.
- `truncated`: the capped lists and partial passes, so a missing value is never read as an absent one. A provider-path file that exceeds its entry limit sets that file's own `paths_truncated` flag without adding `provider_paths` to this list, so check each provider-path file's flag as well.

Read fields with `jq` instead of printing the whole document into context.

## Ingest: ingest_android_surface

`ingest_android_surface` turns the surface document into assets and task facts. It is the preferred path after extraction:

- It registers the app asset and records the APK SHA-256.
- Non-third-party in-scope hosts become `ip` or `subdomain` assets. Eligible embedded URLs become `endpoint` assets with method `UNKNOWN`; userinfo, query and fragment are stripped so query credentials never reach the asset URL.
- Third-party SDKs and out-of-scope hosts are recorded as `third_party_intel` facts. Distinct hosts are sorted by name and only the first 500 are processed; hosts past that limit receive neither assets nor intel facts, and the result does not report the truncation, so treat the host inventory as bounded rather than complete.
- The app package must be a declared app scope root (`task_scope` kind `app`, for example `com.example.app`). The app scope grants no network egress; it only declares what the task is about.
- The result reports the counts (`assets_written`, `endpoints_in_scope`, `hosts_third_party_intel`, `intel_facts_written`, ...). Run it once per APK; a new build (different SHA-256) reconciles only the missing assets/facts while preserving existing ones. The former `frontier_skipped`/seeded-cell fields and the `actor`/`vector` bookkeeping were removed with the coverage suite (`fd4da760`); the tool still accepts and normalizes them for compatibility.

## Device procedures: the android-device skill

The device-facing checks (deeplinks, exported providers/components, insecure logging/storage, WebView behaviour, native code) need a device. The `android-device` skill carries the procedures; the rules that shape every step:

- One app, one device. Test only the package declared as the task's app scope, on the one device the task was given. The device can be shared: do not clear its logs, change its settings, uninstall or stop other packages, or reboot it.
- Controls are recorded, not bypassed. TLS pinning, root or emulator detection, integrity and debugger checks are controls of the app. When one stops a test, record it and leave the question open with `needs_follow_up`. Do not patch or re-sign the APK, and do not hook a check's result.
- Evidence is a command and its verbatim output, recorded with the APK SHA-256 and the device build. A screenshot supports a fact; it does not replace the command output.
- No secret values in notes, findings or chat: mask tokens, passwords and personal data in the command itself, quote the masked line, and reference the file or log line that holds the value.
- The ADB path is pinned to one serial (`ARTEX_ADB_SERIAL`); another serial is refused. Server-wide commands (`host:kill`, `host:forward`, another device transport) and unsafe device services (`reboot`, `tcpip`) are refused; `adb forward` to a loopback port works. `ARTEX_ADB_ENDPOINTS` / `ARTEX_ADB_SERIAL` are read by the panel, and the ADB control-stream filter lives in `sandbox/adbfilter.go`, `sandbox/adbproto.go` and `sandbox/adb_allow.go` (see [SANDBOX.md](SANDBOX.md) for the single-container execution model).
- With the per-task container sandbox removed (`389c82d6`), commands and the ADB client run in the `artex` container under the restricted executor uid; put the Android toolchain (adb/platform-tools/frida) into that image yourself — the root `Dockerfile` does not install it and the new `docker/Dockerfile.android` is not yet referenced by release/CI/compose.

When there is no usable device, do not mark device-only checks as done from static reading alone: record `needs_follow_up` with the reason and continue with the static checks.

## Built-in skill visibility

`android-surface`, `android-device` and `api-recon` are built-in skills shipped in the image's `skills/` directory and visible by default to the pentest and worker agents. The seed is insert-if-absent, so an operator's toggle-off persists across restarts; deleting the skill is the only path that re-seeds it on reinstall. A host `skills/` bind mount overrides the built-in directory.

## End-to-end flow

1. Create a task (`goal` or `ctf`) with the APK as an authorized target and declare the app package as `app` task scope.
2. The worker hashes the APK, runs `artex-android-surface`, and ingests the document with `ingest_android_surface` once per build.
3. Record facts/findings with evidence (command output, captured traffic or replay); keep open questions as facts with `needs_follow_up`.
4. Perform the device checks with the `android-device` skill; leave blocked questions open with `needs_follow_up`.
5. Register every new in-scope backend endpoint seen in app traffic with `insert_assets` (`type: "endpoint"`, URL normalized, method, `service_ip` for IP-literal hosts).
