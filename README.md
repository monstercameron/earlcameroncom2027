# earlcameron.com

[![image](https://github.com/monstercameron/earlcameroncom2027/actions/workflows/image.yml/badge.svg)](https://github.com/monstercameron/earlcameroncom2027/actions/workflows/image.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Earl Cameron's personal site, written in Go from the server to the browser: the client is Go compiled to WebAssembly, the pages are prerendered, and one small container serves them over HTTP/1.1, HTTP/2 and HTTP/3.

![The home page](public/og/home.png)

## What's in it

- **The public site**, in English and Spanish, light and dark: work, projects, services, and a blog with highlighted code, charts, galleries, video and an Atom feed.
- **A blog editor** with live preview, a picture library and two-factor sign-in.
- **A private assistant** at `/chat` for a self-hosted model with an OpenAI-style API. It has projects, file reading and writing, documents and small apps it makes in the conversation, speech, scheduled tasks, MCP connectors, and a notebook with a planner, journal, trips and phonebook. It is off unless you configure a model.

It is built on Earl's own stack, and it was made by directing coding agents. [AGENTS.md](AGENTS.md) and [docs/](docs) hold the instructions and the quality bar they work to.

| | |
|---|---|
| [GoWebFrameWerks](https://github.com/monstercameron/GoWebFrameWerks) | The framework: components, signals, routing, server rendering |
| [GoWebFrameWidgets](https://github.com/monstercameron/GoWebFrameWidgets) | Components, design tokens and charts |
| [GoWebFrameWire](https://github.com/monstercameron/GoWebFrameWire) | The server layer: admission, draining, health |

## Run it

You need Docker or Podman.

```bash
docker build -t earlcameron .
docker run --rm -p 8080:8080 -p 8443:8443/tcp -p 8443:8443/udp \
  -e TLS_SELF_SIGNED=1 -v earlcameron-data:/data earlcameron
```

Open <https://localhost:8443> and accept the throwaway certificate. With Podman, add `--format docker` to the build so that the health check is kept.

### On a real host

Copy `.env.example` to `.env`, set your domains, and start it:

```bash
docker compose up -d --build
```

Certificates come from Let's Encrypt. The `data` volume holds the databases and uploads, so back it up.

To set up the author's account for the blog and the chat, get a one-time link:

```bash
docker compose exec site /server blog-setup-link
```

### Settings

Everything is optional. [.env.example](.env.example) lists all of it.

| Variable | What it does |
|---|---|
| `ACME_DOMAINS`, `ACME_EMAIL` | Names to get Let's Encrypt certificates for |
| `TLS_CERT_FILE`, `TLS_KEY_FILE` | Your own certificate instead |
| `TLS_SELF_SIGNED` | A throwaway certificate, for local use |
| `GLIMMER_URL`, `GLIMMER_KEY` | The chat's model. Without them there is no chat |
| `SPEECH_URL`, `SPEECH_KEY` | A speech service for the chat. Without it, the browser speaks and listens |
| `RAG_URL`, `RAG_KEY` | A store of documents that the chat can search by meaning |
| `BRAVE_API_KEY` | Web search in the chat |

## Develop

Go 1.28rc1 is pinned in [mise.toml](mise.toml).

```bash
go install github.com/monstercameron/GoWebFrameWerks/cmd/fw@v1.27.1
fw dev            # hot reload on http://127.0.0.1:3000
go vet ./... && go test ./...
```

Browser tests are in [tools/qa](tools/qa). They need Node 22 and Chrome, and check accessibility, keyboard use, layout from 320 to 1440 pixels, theme changes, downloads and Lighthouse scores.

GitHub Actions tests every push, builds the image for amd64 and arm64, and pushes it to GHCR.

### Where things are

| Path | What |
|---|---|
| `ui/` | Pages, components and styles, for the server and the browser |
| `chat/`, `cards/` | The assistant: runs, tools, files, notebook |
| `blog/` | The blog's store, sign-in and Markdown |
| `cmd/` | The server, the two WebAssembly clients and the prerender step |
| `docs/` | How each part works, and what must stay true |

## Contributing

This is a personal site, so its content and design are Earl's own. Bug reports and fixes are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md). Report security problems privately, as [SECURITY.md](SECURITY.md) describes.

## License

The code is under the [MIT License](LICENSE). Bundled fonts and libraries keep their own licenses, listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

Earl's name, photographs and writing aren't part of the license. If you build on this code, please replace them with your own.
