# Install ARTEX

ARTEX is self-hosted. The supported setup is Docker Compose, which starts ARTEX and PostgreSQL
together. You need an LLM API key for exploration, but the console starts without one and you can
add it later in the UI.

Docker Compose is the only officially supported path. The other entry points (the one-click script,
release binaries, building the binary yourself) still live in the repository but are not a support
target: expect them to work only as far as the Docker path already does.

| Path | Needs | Support |
| --- | --- | --- |
| Docker Compose | Docker Engine 28+ or Docker Desktop, Compose v2, buildx | Supported |
| Prebuilt GHCR images | Docker Engine 28+ or Docker Desktop, Compose v2 | Supported |
| One-click script | Docker with Compose v2 | Best effort |
| Prebuilt binary or source build | Go 1.26, Node 22, an existing PostgreSQL, Linux started as root | Not supported |

## Requirements

- Docker Engine with the Compose v2 plugin and the buildx plugin. Docker Desktop includes both.
  The checkout build stops at `failed to parse platform` when buildx is missing.
- Rootless Podman is best effort. The Compose stack no longer mounts any engine socket into a
  container (no container gets the host Docker socket); only a separately operated sandbox runner
  (`ARTEX_SANDBOX=required`) would need one, and Compose no longer deploys that runner. Task
  networking, cgroup limits, port publishing and workspace ownership under rootless Podman are not
  verified yet (#799; follow-up to #742).
- PostgreSQL 16 is started by the Compose files. A local binary or a standalone container needs an
  existing database.
- An Anthropic or OpenAI compatible API key for exploration. It can be set in `.env` or later in
  **System, LLM**.
- Ports 8787 (console) and 8788 (recording proxy) free on the host.

## Docker Compose

```bash
git clone https://github.com/BaaRai/ARTEX.git
cd ARTEX
[ -f .env ] || cp .env.example .env   # set POSTGRES_PASSWORD, optionally an LLM key
docker compose build artex
docker compose up -d
docker compose logs artex | grep "Setup token"
```

`docker-compose.yml` is a **single-container** mode: it starts `postgres` and `artex` (plus the
opt-in `ghidra` profile), mounts no host Docker socket, and sets `ARTEX_SANDBOX=off` there. Agent
commands run inside the `artex` container under the restricted executor uid; there is no per-task
worker container, read-only worker root filesystem, `cap_drop`, per-task egress proxy or separate
per-task network. The binary's own default remains `ARTEX_SANDBOX=required` (fail-closed); for
per-task isolation, set `ARTEX_SANDBOX=required` and run your own `artex-runner` (see
[README, Container Sandbox](README.md#container-sandbox-single-container-by-default) and
[docs/SANDBOX.md](docs/SANDBOX.md)). In PowerShell, where `cp` may be missing,
`if (-not (Test-Path .env)) { Copy-Item .env.example .env }` does the same as the `cp` line.

Open <http://localhost:8787>, paste the setup token, then choose the console password.

Check the stack:

```bash
docker compose ps
docker compose port artex 8787
curl -sS http://127.0.0.1:8787/api/health
```

`/api/health` answers `{"ok":true}` without a session. `docker compose port` should show
`127.0.0.1:8787`.

### Docker Desktop on Windows and macOS

Docker Desktop serves host bind mounts in a way that defeats the agent isolation self-test, so the
`artex` container can restart in a loop with `self-test failed`. ARTEX no longer ships a
named-volume overlay: `docker-compose.desktop.yml` was removed when the Compose files collapsed into
`docker-compose.yml`. Run the checkout from a native Linux filesystem (for example WSL2's ext4, not
`/mnt/c`), or bring your own Compose override that replaces `./data`, `./keys` and `./skills` with
Docker-managed named volumes. See the README section
[Docker Desktop on Windows and macOS](README.md#docker-desktop-on-windows-and-macos) for the
bind-mount explanation and how to seed and refresh named volumes.

### Access from another machine

The console binds `127.0.0.1` by default. To reach it from Windows when ARTEX runs in WSL, from a
remote server, or from another host, either keep the loopback binding and use a tunnel:

```bash
ssh -L 8787:127.0.0.1:8787 user@server
```

then open <http://localhost:8787> on your machine, or expose it deliberately:

```bash
# .env
ARTEX_BIND_ADDR=0.0.0.0
```

```bash
docker compose up -d artex
```

Only expose it behind a firewall or a reverse proxy. The setup token protects the first-run claim,
not the console afterwards.

## Other installation paths

- Prebuilt GHCR images: `0.7.1` and later are published and pull anonymously; see
  [Compose stack from the prebuilt image](README.md#compose-stack-from-the-prebuilt-image).
- One-click script: `./install.sh` writes `.env`, builds the images and starts the stack (option
  **1) all-Docker**). The script's local build branch is best effort only.
- Prebuilt binaries, release archives and building the binary from source still live in the
  repository but are **not supported**: see
  [Other installation paths (unsupported)](README.md#other-installation-paths-unsupported) if you
  want to try them anyway.

## Troubleshooting

### `http://localhost:8787` does not answer

1. `docker compose ps` must show `postgres` and `artex` as running, not restarting.
2. `docker compose port artex 8787` must show a mapping. If it prints nothing, you started the wrong
   Compose file or an override removed the ports.
3. `curl -sS http://127.0.0.1:8787/api/health` on the Docker host. If it returns `{"ok":true}`, ARTEX
   is up and the problem is networking or the browser.
4. Read the startup log: `docker compose logs --tail=120 artex`. Do not share the setup token.
5. If the browser is not on the Docker host, see [Access from another machine](#access-from-another-machine).

### The `artex` container restarts in a loop

Look for `self-test failed` or `crash` in the logs. On Docker Desktop, or with Docker Engine inside
WSL2 on `/mnt/c`, move the checkout to a native Linux filesystem (see
[Docker Desktop on Windows and macOS](#docker-desktop-on-windows-and-macos)). On native Linux, check
that `./data`, `./keys` and `./skills` are on a filesystem that enforces POSIX ownership, not a
Windows or 9p mount.

### SELinux denies access to `./data`, `./keys` or `./skills`

On Fedora, RHEL, Rocky or Alma with SELinux enforcing, a bind mount needs a label: private `:Z`
labels on `./data` and `./keys` so only the ARTEX container can read the keys, and a shared `:z`
label on `./skills`, which the sandbox workers read too. The former `docker-compose.selinux.yml`
overlay was removed (the Compose files collapsed into `docker-compose.yml`), so bring your own
override with those labels, for example:

```yaml
services:
  artex:
    volumes: !override
      - ./data:/app/data:Z
      - ./keys:/app/keys:Z
      - ./skills:/app/skills:z
```

(add `- ./skills:/app/skills:ro,z` to a separately run `artex-runner` if you operate one)

pass it with `-f`, or recreate the same labels on the host.

Do not add `:z` to `./data` or `./keys`: a shared label lets other containers on the host read the
encryption keys. Keep secrets out of `./skills` for the same reason. The shared label also lets
processes in other containers write `./skills` where its file permissions allow.

A file in `./skills` can still end up with a label the sandbox workers cannot read. A skill created
in the panel (a new skill, or a new file in one) may get the panel container's private label, and a
file moved into `./skills` on the host keeps the label it had before (`mv` and `cp -a` keep it,
and so does copying over an existing file; only a new file created or copied there gets the shared
label). Restarting a container does not reliably fix this: Podman skips relabeling a volume it has
already relabeled. Relabel the tree on the host (`-H` follows `./skills` if it is a symlink), then
check that the files show `container_file_t:s0`:

```bash
sudo chcon -R -H -t container_file_t -l s0 ./skills
ls -RZ ./skills/
```

### `docker buildx version` fails

Install the buildx plugin:

- Debian/Ubuntu: `sudo apt-get install docker-buildx-plugin`
- Fedora: `sudo dnf install docker-buildx-plugin`
- macOS with Colima: `brew install docker-buildx`

### A local build stops with `agent isolation self-test failed`

A binary started outside Docker (`./install.sh` option 2, `./start.sh`, `./artex`) runs agent
processes as an unprivileged executor (uid 10001), and startup is fail-closed when that isolation
cannot be checked:

- `the server is not root` or `the privilege drop is off`: start ARTEX as root, for example
  `sudo ./start.sh`.
- `the probe did not run through the Bash shim: exit status 126 ... Permission denied`: the key
  directory is the directory of the `artex` binary, which the server makes 0700, so the executor
  cannot run the binary. Builds from this checkout default to `keys/` next to the binary. With an
  older build, start it with `ARTEX_JWT_KEY_DIR="$PWD/keys"`, after moving any existing `jwt.key` and
  `secret.key` into `keys/` (without `secret.key` the stored secrets cannot be decrypted), and
  `chmod 755` the binary's directory once.

### `fork/exec /usr/bin/bash: no such file or directory`

The agent Bash tool starts `bash` before running your command, so your command never ran. This is a
host or image problem, not a command error. Inside the container or on the host:

```bash
ls -l /usr/bin/bash /bin/bash /bin/sh
file /usr/bin/bash
ldd /usr/bin/bash
```

Install bash if it is missing (`apt-get install -y bash` on Debian/Ubuntu, `apk add bash` on Alpine).
If only `/bin/bash` exists, create the expected path with `ln -s /bin/bash /usr/bin/bash` as root, or
use the official Docker image, which includes bash. Restart ARTEX after the fix.

### The top right says `dev`

`dev` means the build carried no version stamp, not a different branch. A checkout built through
`install.sh` or `update.sh` on current main stamps `ARTEX_VERSION` from `git describe` and
`ARTEX_REVISION` from `git rev-parse HEAD`. To identify an older local build, run `git describe
--tags --always --dirty` or `git rev-parse HEAD` in the checkout it was built from. If the checkout is
gone, the image ID and build date are the only remaining identifiers.

### Port 8787 or 8788 is already allocated

Stop the process using the port (`ss -ltnp | grep 8787`) or change the host side of the mapping in
`docker-compose.yml`. The container side stays 8787.

### I lost the setup token

The token is printed at startup. Read it again from the current container log:

```bash
docker compose logs artex | grep -i "setup token"
```

If the first-run setup is already complete, use the console password instead. Restarting the stack
does not reset an existing password.

### The GHCR image cannot be pulled

`ghcr.io/baarai/artex:0.7.2` pulls without GHCR credentials. A `denied` error means the tag is
misspelled or predates the first publish: point `ARTEX_IMAGE` in `.env` at a published tag (`0.7.2`
or later), or use the checkout build in [Docker Compose](#docker-compose).

## Update and back up

Update a checkout build with `./update.sh`, or after a `git pull` rebuild the panel with
`docker compose build artex` and run `docker compose up -d`.
Back up PostgreSQL, `./data` and `./keys`: see [Backups](README.md#backups). A database
dump without `keys/secret.key` cannot restore the encrypted secrets.

## Getting help

Open an installation issue with your OS, Docker setup, installation method, `docker compose ps`,
the exact error and the last 120 log lines. Remove the setup token, passwords, API keys and target
data first. The issue form asks for these fields.
