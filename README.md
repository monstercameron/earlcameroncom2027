# earlcameron.com

Earl Cameron's personal site: a Go app compiled to WebAssembly, prerendered, and served from one small container over HTTP/1.1, HTTP/2 and HTTP/3. It was built by directing coding agents; [AGENTS.md](AGENTS.md) holds the instructions and quality bar they work to.

It runs on Earl's own stack:

- [GoWebFrameWerks](https://github.com/monstercameron/GoWebFrameWerks): the framework
- [GoWebFrameWidgets](https://github.com/monstercameron/GoWebFrameWidgets): components, design tokens and charts
- [GoWebFrameWire](https://github.com/monstercameron/GoWebFrameWire): the server layer

The site is in English and Spanish, with light and dark modes. The blog has a Markdown editor with live preview, two-factor sign-in, highlighted code, charts, video, galleries and an Atom feed.

## Run it with Docker

```bash
docker build -t earlcameron .
docker run --rm -p 8080:8080 -p 8443:8443/tcp -p 8443:8443/udp \
  -e TLS_SELF_SIGNED=1 -v earlcameron-data:/data earlcameron
```

Open https://localhost:8443 and accept the throwaway certificate. With podman, add `--format docker` to the build so the health check is kept.

For a real host, copy `.env.example` to `.env`, set the domains, and run `docker compose up -d --build`. Certificates come from Let's Encrypt. The `data` volume holds the blog's database and uploads, so back it up.

To set up the blog's author account, get a one-time link:

```bash
docker compose exec site /server blog-setup-link
```

## Develop

Go 1.28rc1 is pinned in `mise.toml`.

```bash
go install github.com/monstercameron/GoWebFrameWerks/cmd/fw@v1.18.0
fw dev            # hot reload on http://127.0.0.1:3000
go test ./...
```

GitHub Actions tests every push, then builds the image for amd64 and arm64 and pushes it to GHCR.

## License

[MIT](LICENSE). The fonts in `public/fonts` keep their own SIL Open Font License.
