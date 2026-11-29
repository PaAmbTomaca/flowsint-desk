# flowsint-desk

> Spanish version: [README.md](README.md)

**Public repository on GitHub** · Generated with **Mistral Large 4**

Flowsint (graph OSINT) on your desktop PC, **ephemeral and encrypted**:

- Data exists **in cleartext only in RAM** (tmpfs) while the app is open.
  When you close it (or shut down the PC), nothing is left on the local disk.
- Persistence is **encrypted backups with restic** in a folder of your pCloud.
  With the passphrase, any machine with this CLI recovers everything (data and
  Flowsint's internal secrets: `AUTH_SECRET`, `MASTER_VAULT_KEY_V1`, Postgres/Neo4j
  passwords and the API-key vault).
- **Without modifying Flowsint**: official images are used as-is; everything is
  configured from the outside (compose file embedded in the binary).
- **Without sudo**: rootless containers with all state on tmpfs. Two engines to
  choose from per machine: **rootless Docker** (its own per-session daemon) or
  **rootless Podman** (no daemon).
- Only `127.0.0.1:5273` is published. Neither the API, Neo4j, Postgres nor Redis
  leave loopback. Redis runs without persistence (`--save "" --appendonly no`).

## Why flowsint-desk exists

Flowsint is built for a **server**: its `docker-compose.prod.yml` publishes ports
on `0.0.0.0` and assumes persistent state on disk. On a desktop PC holding
sensitive OSINT data that is not acceptable: we don't want to expose anything
beyond loopback, nor leave cleartext data on the local disk. `flowsint-desk`
wraps Flowsint with those guarantees **from the outside, without touching its
code**: all state lives in tmpfs (RAM) while the session is open —including the
Postgres and Neo4j volumes and the container logs, because the rootless Docker
data-root is on tmpfs—; Redis persists nothing; and the only thing that survives
on disk is the **encrypted** restic repository in pCloud, protected solely by
the passphrase. When the session closes (or the PC shuts down) the tmpfs goes
away with the RAM: nothing cleartext is left on the local disk.

## Credits

All credit for the OSINT engine goes to **[Flowsint](https://github.com/reconurge/flowsint)**
and its team: API, Neo4j graphs, enrichers that spawn containers, encrypted key
vault... a huge job. Our decision to deploy it locally with ephemeral rootless
Docker is based on its architecture (e.g. the Docker socket that `api`/`celery`
mount for the enrichers). This CLI only adds the ephemeral, encrypted desktop
layer on the outside, using the official images as-is.

## Requirements and install

**One command gets the machine ready: `flowsint-desk setup`.** It is a
re-runnable wizard (whatever is already fine is skipped):

1. **Requirements**: checks everything; installs into `~/.local/bin` what needs
   no sudo (restic with its official sha256; on Arch/CachyOS, the rootless
   binaries with the package signature verified) and, for what does need sudo,
   gives you the exact command for your distribution (`apt` on Debian, `pacman`
   on Arch), waits for you to run it and re-checks.
2. **Vault**: locates pCloud Drive, proposes the path and tells a **first
   machine** (creates the vault) from a **second machine** (connects to the
   existing one, creating nothing).
3. **Images**: downloads them to the cache; on a second machine, the same ones
   (by digest) the machine that saved last was running.
4. Optional **smoke test** (`selftest`): a real full cycle with a throwaway
   vault, without touching your data.
5. Start.

The CLI never runs sudo. `setup --yes` asks nothing; `setup --vault PATH` sets
the vault by hand (if you do not use pCloud Drive or it is not detected).

`flowsint-desk doctor` checks **all** requirements and, if anything is missing,
prints the exact step to fix it (`→ arreglar: ...`). With
`flowsint-desk doctor --fix` it automatically fixes everything that does not
require sudo: downloads restic (the build for the machine's architecture) to
`~/.local/bin` verifying its official sha256, the rootless binaries
(`rootlesskit`, `slirp4netns`, `fuse-overlayfs`, `dockerd-rootless.sh`; the
Arch packages, x86_64 only) from the official mirrors, and creates the image cache
and `config.toml` with 0600 permissions. Anything that does require sudo
(`/etc/subuid`/`/etc/subgid`, mounting `/tmp` as tmpfs, sysctls) is only printed.

Checks (those of the chosen engine): Docker's rootless binaries, `docker` and
`docker compose` v2, or else Podman ≥ 5 able to create its user namespace,
with `pasta` and `aardvark-dns`; `newuidmap`/`newgidmap`; entries in
`/etc/subuid` and `/etc/subgid`; user namespaces enabled; kernel ≥ 5.11;
restic ≥ 0.17; `/tmp` on tmpfs with ≥ 8 GiB free; swap in RAM only (zram);
SELinux; ≥ 4 GB free RAM; port free; vault exists and is writable; pCloud
Drive mounted and the vault on its FUSE mount; restic repo initialized; lock
status between machines; `config.toml` with 0600 permissions and no
secret-looking keys; Secret Service keyring; logind waits ≥ 60 s at shutdown;
writable image cache with ≥ 6 GiB free in `$HOME`; HTTPS connectivity to
`ghcr.io` and `github.com`.

Minimal no-sudo install: do not download anything by hand. `flowsint-desk setup`
(or `flowsint-desk doctor --fix`) installs into `~/.local/bin` whatever needs no
sudo, verifying what it downloads (restic against its `SHA256SUMS`; the Arch
packages against their signature), and `flowsint-desk doctor --packages` prints
your distribution's package line for what does need it.

## Usage

```sh
flowsint-desk setup                           # wizard: gets this machine ready end to end
flowsint-desk doctor                          # all requirements, with how to fix each one
flowsint-desk doctor --fix                    # auto-fix what does not need sudo
flowsint-desk init --vault ~/pCloudDrive/flowsint-vault
#   → FIRST machine: asks for the passphrase twice (min. 8; warns below 16),
#     creates the restic repo and the first snapshot, and offers the keyring.
#   → SECOND machine (the vault already has snapshots): asks once, checks the
#     passphrase and does NOT create or modify anything in the vault.
#   → If this machine already used a vault and it is not visible now (pCloud not
#     mounted?), you must type NUEVO before an empty one is created; without a
#     terminal it refuses.
flowsint-desk up                              # unlock, restore and open the UI
#   ✔ vault unlocked · ✔ no lock from another machine · ✔ restored snapshot 3f2a…
#   ✔ Flowsint ready at http://127.0.0.1:5273  (Ctrl+C to save and close)
flowsint-desk status                          # session, lock (host/heartbeat), last snapshot
flowsint-desk backup                          # immediate snapshot of the running session
flowsint-desk snapshots                       # date, host, size, manifest counts
flowsint-desk up --snapshot 3f2a9c…           # start from an older snapshot (hex ID, 8–64 characters)
flowsint-desk down                            # orderly shutdown; if the session died (kill -9), cleans up its leftovers
flowsint-desk unlock                          # remove a stale lock from another machine
flowsint-desk unlock --force                  # break it even if recent (asks you to type SI)
flowsint-desk forget                          # retention (24 h covered, 30 d, 12 m) + prune
#   (restic keep-hourly=N = N hours covered, 1 snapshot per hour, plus the
#    oldest of each bucket; keep-daily/keep-monthly likewise per day/month)
flowsint-desk passwd                          # change the passphrase (also the second copy's, if it is connected)
flowsint-desk verify [ID]                     # is the backup intact? restic check + snapshot sha256, no session needed
flowsint-desk selftest                        # smoke test: real full cycle + a real enricher + abuse attempts against the socket
flowsint-desk images [pull|update|sync]       # this machine's images vs. the last snapshot's; sync matches them by digest
flowsint-desk unlock --restic                 # remove stale restic locks (after a kill -9 in the middle of a backup)
flowsint-desk mirror [--to PATH]              # second copy of the vault (e.g. an external disk); refreshed automatically on close if connected (never created on close)
flowsint-desk engine [docker|podman]          # show this machine's container engine, or switch it
flowsint-desk version
flowsint-desk logs [--tail N] [filter]        # logs of the live session's containers, sanitized (secrets → ***)
```

> Note: the passphrase is resolved in this order: `runDir/passphrase` (tmpfs,
> left by `init` if you do not store it in the keyring; it lasts until the first
> session closes or the machine reboots) → keyring → prompt. If the stored one does
> not open the vault (keyring holding another vault's passphrase, or stale after a
> `passwd` run on the other machine), you are prompted instead of failing.

`up` stays in the foreground: it saves automatically every 10 min (configurable),
renews the lock heartbeat every minute and, on Ctrl+C/SIGTERM, when the terminal
is closed or the ssh connection is lost (SIGHUP), or at system shutdown, takes a
**final snapshot** before tearing everything down and deleting the run
directory. It learns about shutdown from logind (a *delay* inhibitor plus the
`PrepareForShutdown` signal over D-Bus); `systemd-inhibit` is only the fallback
when there is no system D-Bus.

**If the final snapshot fails, the session is NOT closed** (pCloud unmounted,
lock lost, restic error...): closing would wipe from RAM the only copy of the
unsaved work. `up` reports what failed and how old the last good snapshot is;
fix it and repeat Ctrl+C or `down`. To close **without saving**, repeat the
request within 2 minutes (requests that arrive while it is still trying to save
are discarded: an impatient second Ctrl+C does not close without saving; and a
later successful snapshot resets that window). At system shutdown there is no second chance: if
there is no time or pCloud is already gone, the last automatic snapshot stands.

A startup that fails or that you cancel with Ctrl+C is torn down completely
(daemon, containers, restored secrets and dumps): nothing decrypted stays in RAM.

## Container engine: Docker or Podman

`setup` asks once. Both are rootless and give the same guarantees; what changes
is the number of moving parts and how cleanup works.

| | Rootless Docker | Rootless Podman |
|---|---|---|
| What gets installed | docker, compose, rootlesskit, slirp4netns, fuse-overlayfs and a script | one package (`podman`) plus `aardvark-dns` and `passt` |
| How Flowsint starts | `docker compose` | the CLI launches the containers itself |
| Daemon | one per session; containers depend on it | none (only a socket for the enrichers) |
| Cleanup on exit | helper container inside the user namespace | `podman unshare`, works even after a crash |
| Interference with the system Docker | none as long as `DOCKER_HOST` is respected | none by construction |

Images are the same (standard OCI format) and, by design, a vault created with
one engine restores with the other (the dumps are engine-independent), although
that crossing is not exercised in CI. **Switching engines later is not a live toggle**:
`flowsint-desk engine <other>` requires a closed session, deletes the image
cache and sends you back through `setup`. Your data is untouched. Rationale:
[`docs/decisions/0008-two-container-engines.md`](docs/decisions/0008-two-container-engines.md).

## What a snapshot contains (encrypted by restic, only in pCloud)

- `postgres.sql` — plain-text `pg_dump` (restic encrypts and deduplicates afterwards).
- `neo4j.cypher` — APOC export of the whole graph (plain format; restored with
  `cypher-shell -f` into an empty DB; verified in tests: identical except
  `elementId`, which nothing persists outside Neo4j). After restoring, the
  idempotent Neo4j migrations are re-applied (the export does not carry range
  indexes).
- `secrets.env` — Flowsint's internal secrets.
- `manifest.json` — CLI version, image digests, host, date and control counts
  (rows per Postgres table, nodes per label and relationships per type in
  Neo4j) + sha256 of each file. After restoring they are compared; **if they do
  not match, the UI does not start**. Counts are taken before and after the
  dumps: if data changed in between, the dump is repeated (up to 3 times) and,
  if it keeps changing, the snapshot is saved with a warning.

## Security

- **Never as root**: the CLI refuses to start with `euid=0` (no
  `sudo flowsint-desk ...`), so the system's rootful Docker can never be touched
  from here.
- **All state in RAM**: the rootless Docker data-root is on tmpfs, so the
  Postgres/Neo4j volumes and the container logs only live in RAM while the
  session is open; Redis runs with `--save "" --appendonly no`. The only thing
  persistent on disk is the **encrypted** restic repo in pCloud (plus the
  secret-free config and the public image cache). On shutdown the tmpfs
  disappears: data remains locked only in the encrypted exports.
- `umask 077`, `RLIMIT_CORE=0`, no secrets in argv or logs. **Warnings and logs are
  non-compromising**: any external output (compose, restic, `docker logs`) is
  masked first (secrets and passphrase → `***`); if startup fails, `up` dumps the
  involved containers' logs already sanitized, and `flowsint-desk logs` shows them live.
- **Filtered Docker socket**: Flowsint needs a Docker socket for its enrichers
  (subfinder, httpx...). It does not get the real one but a proxy run by the
  CLI that only allows pulling images and launching containers **with no
  mounts, no privileges and no shared network** with other containers, and
  that refuses to inspect the database containers. A bug in Flowsint therefore
  cannot reach your home directory. The proxy decides on the very bytes the
  engine will read: a body with repeated keys, or keys differing only in case,
  is rejected. `docker_socket = "directo"` restores the
  raw socket (warns on every start); `"no"` closes it entirely.
- **Trimmed containers**: every service starts with no capabilities except the
  ones its image needs to boot, cannot gain privileges and cannot dump memory
  to disk (`core=0`). Containers launched by enrichers get no capabilities at
  all and, where the system allows it, a memory and process ceiling they can
  neither raise nor remove.
- **Two copies, and checked**: `mirror` keeps a second copy of the vault
  elsewhere; `up` checks the vault's integrity every 7 days
  (`verify_every_days`) and `status` says when it last did.
- **Images**: the cache is verified by sha256 before loading. Every snapshot records the digest of the images that created it;
  on restore `up` warns if this machine runs different ones and `images sync`
  matches them. Pin `flowsint_version` to stop depending on `latest`.
- **System shutdown**: `up` is told when shutdown begins (logind) and takes the
  final snapshot right then. The window is set by logind (5 s by default):
  `doctor` tells you how to extend it. If it does not fit, the last automatic
  snapshot stands.
- **Swap**: tmpfs can be paged out to swap. If your swap is on disk and
  unencrypted (typical with hibernation), session data may end up in clear on
  disk. `doctor` warns about any non-zram swap; do not hibernate with the
  session open.
- 🔎 **Full repo audit** (2026-11-26): [`docs/security/2026-11-26-auditoria-repo.md`](docs/security/2026-11-26-auditoria-repo.md) (Spanish) — 20 bugs fixed (data loss on close, `init` on an existing vault, retention that deleted nothing, lock with duplicate hostnames...) and what is still open.
- 🛡 **Severe security audit** (2026-11-20): [`docs/security/2026-11-auditoria-seguridad.md`](docs/security/2026-11-auditoria-seguridad.md) — findings with severity, evidence and mitigations (2 high: images without digest pin and rootless socket mounted in api/celery; 3 medium; 8 controls verified green).
- The passphrase
  reaches restic via `RESTIC_PASSWORD_FILE` (a 0600 file in tmpfs, deleted at
  the end).
- Before writing anything, `statfs` verifies the run directory is on tmpfs
  (`TMPFS_MAGIC`); otherwise it refuses.
- The system (rootful) Docker is never touched: everything goes through
  `DOCKER_HOST` to the session's rootless socket.
- Cross-machine lock: `flowsint-desk.lock.json` in the vault with host, pid,
  boot_id and heartbeat (15 min). pCloud is not atomic: this protects one
  person with two machines, not real concurrency. Before each snapshot (and on
  every heartbeat) the lock is re-read: if the file has disappeared it is taken
  again; if another machine holds it or it cannot be read, nothing is saved and
  it warns loudly.
- After a `kill -9` or power cut, the next `up` detects the leftovers of the
  same `boot_id`, kills the orphan daemons, wipes them and restores the last
  snapshot. Anything left in cleartext (passphrase, secrets, dumps) is deleted
  as soon as that `up` (or `down`) starts; the engine's state is wiped after
  the images are loaded.
- The image cache (`~/.cache/flowsint-desk/images/`) does live on disk: public
  images contain no user data.

## Configuration

`~/.config/flowsint-desk/config.toml` (0600, **no secrets**):

```toml
vault_path = "/home/your-user/pCloudDrive/flowsint-vault"
port = 5273
save_interval_min = 10
keep_hourly = 24
keep_daily = 30
keep_monthly = 12
verify_every_days = 7          # how often `up` checks the vault's integrity (0 = never)
mirror_path = ""               # second copy of the vault; set by `flowsint-desk mirror --to PATH`
engine = "docker"              # container engine: "docker" | "podman" (chosen in setup; switch with: flowsint-desk engine)
docker_socket = "filtrado"     # Docker socket Flowsint sees: "filtrado" (filtered) | "directo" (raw) | "no"
flowsint_version = "latest"    # Flowsint image tag; pin it (e.g. "1.2.10") so the version never changes by accident
```

## Documentation

Most documentation is in Spanish.

- 📘 **[Manual](docs/manual/README.md)**: install, daily use, backups and
  recovery, command and configuration reference, troubleshooting, security,
  architecture and development.
- 🧭 **[Decisions](docs/README.md#decisiones-decisions)** (ADR 0001–0013): why
  things are the way they are. ADR 0008 (two container engines) is in English.
- 🗺️ **[Visual map](docs/mapa-arquitectura.html)** of the architecture (open it
  in a browser).
- 🛡 **[Audits](docs/security/)** and **[security policy](SECURITY.md)**.
- 📝 **[Changelog](CHANGELOG.md)** · **[Contributing](CONTRIBUTING.md)** ·
  **[Rules for coding agents](AGENTS.md)**.

## Development

```sh
go build -o dist/flowsint-desk .
go vet ./...
go test ./...     # no Docker or restic needed: lock, snapshot, config, redaction logic...
```

CI (`.github/workflows/ci.yml`) runs on every push: build + vet + test; the
requirements check inside Arch, Debian 13 and Fedora containers; and the **real
full cycle** (`setup` + smoke test with genuine Flowsint and restic) with both
engines, including a real enricher through the filtered socket and seven ugly
cases (wrong passphrase, `kill -9`, vault unreachable on close, closing the
terminal (SIGHUP), second machine...). What CI cannot cover — pCloud, keyring,
system shutdown — is only validated by real use: `selftest` works with a
throwaway vault in `/tmp`, with no keyring and without shutting anything down.
