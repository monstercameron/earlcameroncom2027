# Contributing

This is a personal site, so its words, design and direction are Earl's. Bug reports are welcome, and so are fixes for accessibility, speed, security and broken behaviour. For anything larger, please open an issue first.

1. Read [AGENTS.md](AGENTS.md) for the commands and conventions, and the document in [docs/](docs) for the part you are changing. They apply to people as much as to coding agents.
2. Keep the change small, and add a test that fails without it.
3. Run the checks:

   ```bash
   go vet ./... && GOOS=js GOARCH=wasm go vet ./ui ./cmd/client ./cmd/private
   go test ./...
   ```

4. If a page changed, look at it in both themes, both languages and at 320 pixels wide, and run the browser checks in [tools/qa](tools/qa).

Never put keys, personal data or real addresses in code, tests or screenshots.

Faults in the framework belong in the [GoWebFrameWerks](https://github.com/monstercameron/GoWebFrameWerks/issues), [GoWebFrameWidgets](https://github.com/monstercameron/GoWebFrameWidgets/issues) or [GoWebFrameWire](https://github.com/monstercameron/GoWebFrameWire/issues) repository.

By contributing you agree that your work is released under the [MIT License](LICENSE).
