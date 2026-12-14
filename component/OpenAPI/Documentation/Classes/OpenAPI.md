# OpenAPI

`cs.OpenAPI.OpenAPI.new({target : Text})` creates the public API facade for the
`openapi` CLI-backed 4D component. Inside the component itself, the class is
`cs.OpenAPI`; in a host project, it is `cs.OpenAPI.OpenAPI`.

`target` may be omitted on macOS (`macOS-universal`). On Windows, explicitly
pass `"Windows-x64"`. Other target values return `unsupported_architecture`.

## Synchronous Operations

| Method | Result |
| --- | --- |
| `version() : Object` | Returns `{protocol:1,version:"1.1.10"}` in `result.value` |
| `probe(text : Text) : Object` | Quoting/UTF-8 round-trip probe returning `{protocol:1,text}` |
| `inspect(project : Variant) : Object` | Extracts 4D project IR metadata (defaults to host database folder) |
| `generate(options : Object) : Object` | Generates deterministic OpenAPI 3.1 YAML/JSON specification |
| `validate(file : Variant; strict : Boolean) : Object` | Validates an OpenAPI 3.1 YAML/JSON file |
| `diff(oldFile : Variant; newFile : Variant; strict : Boolean) : Object` | Compares two OpenAPI specifications for breaking/non-breaking changes |
| `export(options : Object) : Object` | Exports TypeScript, Swift, Kotlin, C#, Dart models or Postman v2.1.0 JSON |
| `init(project : Variant) : Object` | Initializes `openapi.yaml` and `openapi-overlay.yaml` templates |

All synchronous methods close stdin immediately, run with a 30-second timeout,
and return `{ok:true, stdout:Text, stderr:Text, exitCode:0, value:Object}` on
success or `{ok:false, error:{code, message{, details}}}` on failure.

For `version`, the CLI emits `{"protocol":1,"version":"1.1.10"}`.

## Asynchronous Documentation & Mock Server

| Method | Description |
| --- | --- |
| `start(options : Object; event : Object) : Object` | Starts an embedded HTTP server (`serve` or `mock`) via `4D.SystemWorker` |
| `stop()` | Gracefully shuts down the owned server instance via stdin EOF |
| `terminate() : Boolean` | Terminates any active OpenAPI server in this 4D instance and waits for release |

`start` options:
- `mock` (`Boolean`, optional): run embedded mock REST server instead of Scalar docs UI.
- `project` (`Text | 4D.Folder | 4D.File`, optional): target 4D project (defaults to host database folder).
- `file` (`Text | 4D.File`, optional): existing OpenAPI YAML/JSON spec file.
- `listen` (`Text`, optional): literal IP and port (defaults to `"127.0.0.1:0"`).
- `token` (`Text`, optional): optional Bearer token for documentation endpoints.
- `allowLAN` (`Boolean`, optional): permit binding a non-loopback literal IP.

```4d
var $openapi : cs.OpenAPI.OpenAPI
var $target : Text
$target:="macOS-universal"
If (Is Windows)
	$target:="Windows-x64"
End if
$openapi:=cs.OpenAPI.OpenAPI.new($target)

var $gen : Object
$gen:=$openapi.generate(New object("format"; "yaml"))
If ($gen.ok)
	// $gen.value.spec holds the OpenAPI 3.1 YAML
End if
```
