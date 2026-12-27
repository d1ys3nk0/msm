# MSM

macOS Settings Manager is being implemented as a standalone Go command. The current foundation builds and exposes the command interface, but backup and recovery are not yet implemented and return an error. Do not use it to manage preferences yet.

## Build and test

Go 1.27.5 or later is required. No Python runtime or workspace is needed to build this project.

```sh
go test ./...
go build -o msm .
./msm --help
```

## Intended command contract

- `msm backup DIRECTORY [--all]` captures preferences to a directory.
- `msm recover FILE_OR_DIRECTORY [--all]` reviews changes interactively.
- `msm recover --dry FILE_OR_DIRECTORY [--all]` compares without writes or prompts.

`--all` bypasses filters, including explicit exclusions, but does not bypass validation. A complete dry comparison returns 0 even if differences exist; errors or incomplete input return 1, interruption returns 130, and invalid usage returns 2. Legacy interactive recovery returns 0 for completed reviews, deliberate quit, and declining an incomplete capture; EOF or interruption returns 130. Callers cannot distinguish those legacy 0 outcomes by exit status alone. The forthcoming recovery implementation must preserve this observed behavior while exposing any completion distinction explicitly if needed.

## Version 1 files

A snapshot is a JSON object with exactly `version`, `created_at`, `source`, `complete`, `errors`, and `entries`. Version is 1; source has `macos` and `host`; errors contain `scope`, `domain`, and `message`; entries contain `scope`, `domain`, `key`, and a typed `value`. Scopes are `any-host` and `current-host`; identity is the scope, domain and key tuple. Values are objects with `type` and `value`. Types include `bool`, `int`, `float`, `string`, `data` (base64), `date`, `absolute-date`, `array`, and `dict`; collections recursively contain typed values. Non-finite floats use `nan`, `+inf`, or `-inf` strings. Absolute dates represent finite CoreFoundation seconds outside the ordinary date range. Dates include a time zone. Completeness agrees with the absence of errors.

A directory uses `.msm-index.json` with `version` and a `files` object mapping logical names to filenames, and `.msm-exclusions.json` with `version`, `exclusions`, and `errors`. An exclusion has `scope`, `domain`, `key`, and `reason`. Recovery validates the entire indexed input, including duplicate JSON fields and duplicate preference identities, before accessing preferences. Index and exclusion metadata are not snapshots. The files in `testdata` are synthetic reference examples; their snapshot values were encoded and validated by the legacy implementation, with fixed synthetic metadata. They contain no real preferences.

The wire structs in `snapshot` preserve raw typed payloads; they are not a validator. Strict decoding, capture, storage, and recovery remain separate implementation work.

## License

Apache License 2.0. See [LICENSE](LICENSE).

### Legacy reference outcomes

The synthetic directory is loadable after copying it to an owner-only directory and setting its files to mode 0600; Git does not preserve those privacy modes. `testdata/expected.json` records exact legacy output and status for `--all` comparisons with all seven fixture settings missing: dry preview, skipping every setting, quitting at the first prompt, and EOF at the first prompt. The expected output is generated against a fake backend and contains only synthetic data. To verify it when the legacy modules are available locally, run `PYTHONPATH=<reference-modules> python3 -B testdata/reference.py`. This script uses a private temporary copy and never accesses native preferences. It is not required for public builds or CI.

The legacy backup summary is `Saved N settings across N updated snapshots to DIRECTORY; N snapshots unchanged`, followed by `excluded: N` and optional reason counts. Partial capture or publication errors yield status 1 and error records; a complete backup yields 0. Dry preview prints `added: N, modified: N, matching: N`, followed by the exclusions count; differences alone still yield 0. Incomplete input, invalid or unreadable files, or read errors yield 1; interruption yields 130. Interactive recovery prints `matching: N, updated: N, skipped: N, failed: N` and the exclusions count. Invalid input, non-terminal input, and read, write, or verification failures yield 1; EOF and interruption yield 130. Prior approved writes remain after a later failure. Argument errors yield 2. A deliberately declined incomplete capture or early quit yields 0, as does a completed review.
