# _Process (internal convention)

`cs._Process.new().execute(file : 4D.File; arguments : Collection) : Object`
executes a bundled native executable via `4D.SystemWorker` with explicit OS-specific
command-line argument quoting (`macOS` backslash/quote escaping and `Windows` CRT rules),
UTF-8 text I/O, a 30-second timeout, and immediate `closeInput()`.
