# icai-go

Single-binary Go + Svelte reader for the ICAI Journal & Compendium library.
Rewrites the web reader (`app.py`, `index.html`, `login.html`) while leaving
the existing Python scraping, splitting, and indexing scripts untouched.

## Paths

- **Library:** `/mnt/d/PythonTools/icai` (Linux) / `D:\PythonTools\icai` (Windows).
  Override with `--library` or `ICAI_LIBRARY_DIR`.
- **Data:** `/mnt/d/ToolData/icai/` (Linux) / `D:\ToolData\icai\` (Windows).
  Override with `ICAI_HOME`. Stores `.env`, `read_articles.json`, `session.secret`,
  and `backups/`.

## Configuration

Create `<data-dir>/.env` with required credentials (no defaults exist):

```env
APP_USERNAME=your-user
APP_PASSWORD=your-strong-password
```

## Running

```sh
icai --host 127.0.0.1 --port 8000
```

Flags:
- `--host` — bind address (default `127.0.0.1`)
- `--port` — listen port (default `8000`)
- `--library` — override library directory (`ICAI_LIBRARY_DIR`)
- `--ui-dir` — serve `index.html`, `login.html`, and `pdfjs/` from disk
- `--version` — print version and exit

## Development

```sh
task check   # gofumpt, go vet, staticcheck, go test
task fmt     # format with gofumpt
```
