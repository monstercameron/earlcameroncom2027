# Browser checks

They need Node 22 and `google-chrome-stable`. Run `npm install` here once.

## The public site

`run.sh` runs every check against a running production container and exits with 1 if any fails. [docs/quality.md](../../docs/quality.md) says what each one enforces.

```bash
mise exec node@22 -- tools/qa/run.sh https://127.0.0.1:18443
```

## The chat

The suites in `chat/` drive the chat page against stand-ins, so they need no model, account or network. Everybody and everything in the stand-ins is made up.

| Folder | Stands in for |
|---|---|
| `fakeglimmer/` | The model. It does what a message says, such as `say hello` or `call NAME JSON`, and speaks and listens too |
| `parrot/` | The speech service, in tones |
| `fakeconnector/`, `harbour/` | MCP connectors |
| `almanac/` | Google Calendar, Gmail and the document library |

Start the stand-ins and a server with an empty `DATA_DIR`:

```bash
go run ./tools/qa/fakeglimmer &      # 127.0.0.1:8799
go run ./tools/qa/fakeconnector &    # 127.0.0.1:8798
DATA_DIR=$(mktemp -d) GLIMMER_URL=http://127.0.0.1:8799 GLIMMER_KEY=k \
  SPEECH_URL=http://127.0.0.1:8799 SPEECH_KEY=k \
  GOOGLE_STANDIN=http://127.0.0.1:8798/google \
  RAG_URL=http://127.0.0.1:8798/rag RAG_KEY=k fw dev
```

Open the setup link from the log to make an account, sign in, and put the value of the `ec_admin` cookie in a file. Then run a suite at both sizes:

```bash
cd tools/qa/chat
BASE=http://127.0.0.1:3000 COOKIE=/path/to/cookie node notebook.mjs 1440 900
BASE=http://127.0.0.1:3000 COOKIE=/path/to/cookie node notebook.mjs 390 844
```
