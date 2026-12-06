# _CLI (internal convention)

`cs._CLI.new(executableName : Text; target : Text)` resolves the bundled
native `openapi` CLI executable from `/RESOURCES/bin/macOS/openapi` or
`/RESOURCES/bin/Windows/openapi.exe` and delegates synchronous execution to
`cs._Process`.

macOS supports omitted target or `"macOS-universal"`. Windows requires explicit
`"Windows-x64"`. No PATH lookup, shell execution, or runtime download occurs.
