# MSM

macOS Settings Manager captures and reviews the invoking user's accessible CoreFoundation preferences as version 1 snapshots. It is a standalone Go command and needs no Python runtime or adjacent workspace.

## Build and installation

CI runs portable checks on Linux. Version tag pushes also run the native tests, build and CLI smoke check on macOS with cgo, because CoreFoundation requires Apple tooling.

Build on macOS with Go 1.27.5, Xcode command line tools and cgo enabled. For a versioned build, use the full source commit as `REVISION`:

```sh
REVISION=$(git rev-parse HEAD)
CGO_ENABLED=1 go test ./...
CGO_ENABLED=1 go build -trimpath -ldflags "-X main.version=v0.1.0 -X main.revision=$REVISION" -o msm .
./msm --version
```

Packaged releases for macOS arm64 and amd64 are available on [GitHub Releases](https://github.com/d1ys3nk0/msm/releases). Download the matching archive and `SHA256SUMS`, then verify its checksum before extracting and placing `msm` on your PATH:

```sh
shasum -a 256 -c SHA256SUMS
```

The checksum file may list both archives, so verification requires both files or a checksum file containing only the downloaded archive's line. Check the release's actual signing status and platform requirements before installation; checksums alone do not authenticate their publisher.

## Usage and safety

```text
msm backup DIRECTORY [--all]
msm recover FILE_OR_DIRECTORY [--all]
msm recover --dry FILE_OR_DIRECTORY [--all]
msm --version
```

Backup captures accessible current-user application and global domains, for any-host and current-host scopes. It creates private snapshot files and an index, and reports excluded entries and capture errors. An existing destination must be owner-private; its parent must exist. Unchanged snapshots retain their contents and timestamps. Publication uses locks and atomic replacement, with rollback for ordinary publication errors. Abrupt termination or failed obsolete-file cleanup can leave an orphan file; inspect the directory before retrying. Unresolved writer journals block publication.

By default, curated native settings and application shortcuts are selected alongside filtered application preferences. Explicit exclusions, state-like keys, binary values and large values can be excluded; collections are filtered as whole values. The telemetry namespace rules generalize matching opaque identifiers, so they can exclude more domains than a single observed name. `--all` bypasses all filters including explicit exclusions, but never validation. Filters are not a privacy guarantee: snapshots and interactive output may contain sensitive values and host metadata. Protect the destination and review material before sharing. Keychain items, inaccessible sandbox preferences, system-wide settings and arbitrary files are outside scope. Domain discovery uses the deprecated CoreFoundation application-list API, whose availability and completeness can change with macOS.

When the destination is inside a Git repository, backup requires Git and an unlocked git-crypt configuration with committed, unchanged attributes protecting all snapshot paths, required clean and smudge filters, and a matching key. It fails closed if repository discovery or protection cannot be verified. Outside a Git repository, git-crypt protection is not provided: owner-private filesystem permissions are the fallback, not encryption. Use an appropriately protected location.

Recovery validates the entire input before reading preferences, including excluded entries. Directory recovery uses only indexed files and requires owner-private directory and files. Direct-file recovery requires a regular file and rejects a symlink as the final component; it does not require owner-private file permissions. Parent path symlinks are not a general containment guarantee. Only the supported version 1 format is accepted; noncanonical or otherwise invalid representations may be rejected.

Use `--dry` to compare without prompts, writes, synchronization or service restarts. Interactive recovery requires a terminal and asks for each missing or different top-level setting: update, skip, or quit; Enter skips. Collections are handled as whole values. Current-only keys are retained, and current-host values map to the destination host. Incomplete captures require acknowledgment. The command rereads before writing and asks again if a setting changed; approved writes are synchronized and verified. Earlier approved writes remain if a later operation fails or is interrupted.

A complete dry comparison returns 0 even with differences; errors or incomplete input return 1, interruption 130, and invalid arguments 2. Interactive recovery returns 0 for a completed review, deliberate quit, or declined incomplete capture; EOF or interruption returns 130, and invalid input, non-terminal input or read/write/verification failures return 1. For a successful interactive session, stderr contains `recovery: review complete` or the explicit `recovery: aborted` marker, distinguishing the otherwise identical 0 outcomes.

## Version 1 files

A snapshot is a JSON object with exactly `version`, `created_at`, `source`, `complete`, `errors`, and `entries`. Version is 1; source has `macos` and `host`; errors contain `scope`, `domain`, and `message`; entries contain `scope`, `domain`, `key`, and a typed `value`. Scopes are `any-host` and `current-host`; identity is the scope, domain and key tuple. Values are objects with `type` and `value`. Types include `bool`, `int`, `float`, `string`, `data` (base64), `date`, `absolute-date`, `array`, and `dict`; collections recursively contain typed values. Non-finite floats use `nan`, `+inf`, or `-inf` strings. Absolute dates represent finite CoreFoundation seconds outside the ordinary date range. Dates include a time zone. Completeness agrees with the absence of errors.

A directory uses `.msm-index.json` with `version` and a `files` object mapping logical names to filenames, and `.msm-exclusions.json` with `version`, `exclusions`, and `errors`. An exclusion has `scope`, `domain`, `key`, and `reason`. Recovery validates the entire indexed input, including duplicate JSON fields and duplicate preference identities, before accessing preferences. Index and exclusion metadata are not snapshots. The files in `testdata` are synthetic reference examples; their snapshot values were encoded and validated by the legacy implementation, with fixed synthetic metadata. They contain no real preferences.

The wire structs in `snapshot` preserve raw typed payloads; decoding validates the input before recovery.

## Legacy reference outcomes

The synthetic directory is loadable after copying it to an owner-only directory and setting its files to mode 0600; Git does not preserve those privacy modes. `testdata/expected.json` records exact legacy output and status for `--all` comparisons with all seven fixture settings missing: dry preview, skipping every setting, quitting at the first prompt, and EOF at the first prompt. The expected output is generated against a fake backend and contains only synthetic data. To verify it when the legacy modules are available locally, run `PYTHONPATH=<reference-modules> python3 -B testdata/reference.py`. This script uses a private temporary copy and never accesses native preferences. It is not required for public builds or CI.

The legacy backup summary is `Saved N settings across N updated snapshots to DIRECTORY; N snapshots unchanged`, followed by `excluded: N` and optional reason counts. Partial capture or publication errors yield status 1 and error records; a complete backup yields 0. Dry preview prints `added: N, modified: N, matching: N`, followed by the exclusions count; differences alone still yield 0. Incomplete input, invalid or unreadable files, or read errors yield 1; interruption yields 130. Interactive recovery prints `matching: N, updated: N, skipped: N, failed: N` and the exclusions count. Invalid input, non-terminal input, and read, write, or verification failures yield 1; EOF and interruption yield 130. Prior approved writes remain after a later failure. Argument errors yield 2. A deliberately declined incomplete capture or early quit yields 0, as does a completed review.

## License

Apache License 2.0. See [LICENSE](LICENSE).
