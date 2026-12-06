# _OpenAPIAgent (internal convention)

Manages an asynchronous `openapi serve --protocol` or `openapi mock --protocol`
`4D.SystemWorker` child process on the `.openapi` cooperative worker, reading the
NDJSON `ready` frame (`{"protocol":1,"kind":"ready","url":...,"port":...}`) and
closing stdin on `stop()` / `terminate()`.
