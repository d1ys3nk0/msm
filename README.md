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
