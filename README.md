# OpenAPI

Native, cross-platform OpenAPI 3.1 specification generator, interactive Scalar UI documentation server, and 4D component (`OpenAPI.4dbase`) for 4D 20.7+ / 21 LTS and later.

[![CI](https://github.com/miyako/OpenAPI/actions/workflows/ci.yml/badge.svg)](https://github.com/miyako/OpenAPI/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/miyako/OpenAPI)](https://goreportcard.com/report/github.com/miyako/OpenAPI)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

---

## Key Features

- **4D Component (`OpenAPI.4dbase`)**: Native universal macOS (signed & notarized) + Windows x64 CLI-backed 4D component exposing `cs.OpenAPI.OpenAPI`.
- **Hybrid Extraction**: Combines authoritative 4D project metadata (`catalog.4DCatalog`, `HTTPHandlers.json`), scoped class declaration analysis, and `tool4d` runtime introspection without requiring a full 4D AST parser.
- **Full ORDA Coverage**: Automatically generates endpoints for exposed DataClasses (`/rest/{DataClass}` and `/rest/{DataClass}({key})`), CRUD operations, attributes, and ORDA query parameters (`$top`, `$skip`, `$filter`, `$orderby`, etc.).
- **Exposed Class Functions**: Discovers class functions across all 5 target surfaces (`DataStore`, `DataClass`, `Entity`, `EntitySelection`, `Singleton`), including `onHTTPGet` GET queries and POST JSON bodies.
- **Custom HTTP Handlers**: Maps literal routes and regex route patterns from `HTTPHandlers.json` (preserving regex patterns via `x-4d-regexPattern`).
- **Intermediate Representation (IR v1)**: Clear, decoupled, versioned JSON data contract validated by JSON Schema (`schemas/ir-v1.schema.json`).
- **Independent Documentation Server**: Embedded HTTP server running modern Scalar UI at `/docs`, with `/openapi.yaml`, `/openapi.json`, and `/health` endpoints. Runs independently of the 4D Web Server.
- **Deterministic Output**: Byte-identical output on repeated runs with stable key sorting and manifest support.
- **Zero External Runtime Dependencies**: Single native standalone executable and self-contained `.4dbase` component package.

---

## Use from 4D

Install `OpenAPI.4dbase` in your host project's `Components/` folder, or declare the `miyako/OpenAPI` GitHub dependency in `Project/Sources/dependencies.json`:

```json
{"version":2100,"dependencies":{"OpenAPI":{"github":"miyako/OpenAPI","tag": "1.1.0"}}}
```

New component tags are **prefix-free** SemVer (`1.1.0`, never `v1.1.0`; legacy CLI-only tags such as `v0.1.0` are historical baselines only).
This is not [Follow 4D version](https://blog.4d.com/follow-4d-version-a-smarter-way-to-manage-your-dependencies/):
that separate convention uses host-aligned tags such as `20.2.3` and `20R3.2`.
Do not select Follow 4D for this component's ordinary SemVer releases.

### Component API (`cs.OpenAPI.OpenAPI`)

```4d
var $target : Text
$target:="macOS-universal"
If (Is Windows)
    $target:="Windows-x64"
End if

var $openapi : cs.OpenAPI.OpenAPI
$openapi:=cs.OpenAPI.OpenAPI.new($target)

// Inspect API surface, generate OpenAPI 3.1 YAML/JSON, validate, diff, export
var $inspect : Object
$inspect:=$openapi.inspect(Folder(fk database folder; *))

var $spec : Object
$spec:=$openapi.generate(New object(\
    "project"; Folder(fk database folder; *); \
    "output"; Folder(fk database folder; *).file("openapi.yaml"); \
    "format"; "yaml"))

// Start the independent Scalar UI server on loopback
var $state : Object
$state:=$openapi.start(\
    New object("project"; Folder(fk database folder; *); "listen"; "127.0.0.1:8088"); \
    New object("onStatus"; Formula(On_OpenAPI_Status($1; $2))))
```

### Protocol v1 Contract

| Invocation | Result |
| --- | --- |
| `openapi --version` | `{"protocol":1,"version":"21.0.4"}` + LF |
| `openapi probe --text "literal"` | `{"protocol":1,"text":"literal"}` + LF |
| `openapi inspect --project <dir> --protocol` | `{"protocol":1,"project":{...}}` + LF |
| `openapi generate --project <dir> --protocol` | `{"protocol":1,"spec":"..."}` + LF |
| `openapi validate --file <spec> --protocol` | `{"protocol":1,"valid":true,...}` + LF |
| `openapi diff --old <a.yaml> --new <b.yaml> --protocol` | `{"protocol":1,"changes":[...]}` + LF |
| `openapi export --project <dir> --target typescript --protocol` | `{"protocol":1,"code":"..."}` + LF |
| `openapi serve --protocol` | Loopback server lifecycle JSON frames (`ready`, `stopped`) tied to stdin EOF |
| Invalid arguments/protocol | Exit 2; structured error diagnostics on stderr |

---

## Standalone CLI Installation & Build

Build from source with Go 1.23+:

```bash
git clone https://github.com/miyako/OpenAPI.git
cd OpenAPI
go build -o 4d-openapi ./cmd/4d-openapi
```

Standalone CLI archives (`OpenAPI-cli-macos-universal.zip`, `OpenAPI-cli-windows-x64.zip`) are also published alongside each component release.

### Quick Start (CLI)

```bash
# 1. Inspect project API surface
./4d-openapi inspect --project /path/to/MyApp.4DProject

# 2. Generate deterministic OpenAPI 3.1 YAML
./4d-openapi generate --project /path/to/MyApp.4DProject --output ./dist/openapi.yaml --format yaml

# 3. Serve interactive Scalar UI docs
./4d-openapi serve --file ./dist/openapi.yaml --listen 127.0.0.1:8088

# 4. Export client models & Postman collection
./4d-openapi export --project ./MyApp.4DProject --target typescript --output ./dist/api.d.ts
./4d-openapi export --project ./MyApp.4DProject --target swift --output ./dist/Models.swift
./4d-openapi export --project ./MyApp.4DProject --target postman --output ./dist/collection.json
```

---

## Reusable GitHub Action

Use `miyako/OpenAPI` in your 4D repository's GitHub Actions workflow to automatically generate, validate, or export specs in CI:

```yaml
name: Generate OpenAPI
on: [push, pull_request]

jobs:
  openapi:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Generate OpenAPI 3.1 Spec
        uses: miyako/OpenAPI@v1
        with:
          command: generate
          project: ./Project
          output: openapi.yaml
          strict: true
```

---

## Build, Verification & Release Policy

```sh
python3 -m unittest discover -s tests -v
python3 scripts/workflow_contract.py --root .
python3 scripts/generate_icons.py --check
(cd cli && go test -v ./...)
python3 scripts/ci_config.py download-tool4d --root .
python3 scripts/accept_local.py --root . --repository miyako/OpenAPI \
  --tool4d .tools/tool4d.app/Contents/MacOS/tool4d --cross
```

- Canonical CI/release workflow contract: `workflow-contract.json`, checked by `scripts/workflow_contract.py` (with PyYAML from `tooling/requirements-workflow.txt`).
- Free macOS ARM64 `tool4d` pin: `20.7` build `101905` in `package.json`.
- Signing & notarization policy (`release-policy.json`): `["*"]` on `main`, requiring [user-owned-credential-setup-and-reuse](AGENTS.md#user-owned-credential-setup-and-reuse) via `scripts/set-release-secrets.sh`.
- See [AGENTS.md](AGENTS.md) for the full component packaging and release playbook.

---

## Command Reference

| Command | Description |
| :--- | :--- |
| `generate` | Extract 4D metadata and generate OpenAPI 3.1 YAML/JSON (with `--watch`) |
| `serve` | Run embedded HTTP server with interactive Scalar UI docs |
| `inspect` | Summarize DataClasses, functions, handlers, and diagnostics |
| `dependencies` | Manage and lock component dependencies (`list`, `verify`, `lock`) |
| `validate` | Validate an OpenAPI 3.1 specification file |
| `diff` | Compare two specifications and detect breaking changes |
| `export` | Export client models (`typescript`, `swift`, `kotlin`, `csharp`, `dart`, `postman`) |
| `init` | Initialize starter `openapi.yaml` and `openapi-overlay.yaml` |
| `mock` | Run embedded mock 4D REST server matching the specification |

For detailed flags and exit codes, see [CLI Reference](docs/cli-reference.md).

---

## Examples & Guides

- [Complete Demo Project](examples/README.md)
- [Architecture Overview](docs/architecture.md)
- [4D-to-OpenAPI Mapping Specification](docs/mapping-specification.md)
- [4D Integration Guide](4d-integration/README.md)
- [Development Guide & ADRs](docs/development.md)

---

## License

MIT License. See [LICENSE](LICENSE) for details.


## Component package layout and releases

The authoritative component version is stored in the root `Info.plist` and is
synchronized with `package.json`, `template.json`, CLI metadata, documentation
and host contracts. Release archives contain `<repository>.4dbase/Contents/`
with `Contents/Info.plist` and the component resources under `Contents/`.

For tool4d 20.8 host acceptance only, `scripts/test_4d.py` stages a temporary
exact-byte runtime view with the archived `.4DZ`, `Resources`, and `Libraries`
adjacent to one another. This view is test-only and is never substituted for the
strict `Contents/`-based release ZIP.

Run **Build** on `main` with the optional semantic `mode` input (patch is the
default). One dispatch bumps and synchronizes the plist and other version
surfaces, commits the prepared source, validates that exact commit, and uses
the bumped version as the prefix-free tag. The former standalone version-bump
workflow is no longer used. Existing tags, releases and signing policy entries
are not rewritten.
