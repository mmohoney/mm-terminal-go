# mm-terminal-go

A single-file Windows terminal client for [Mattermost](https://mattermost.com), written in Go with no third-party libraries. Developed and tested against Mattermost 12.0.1.

## Requirements

- Windows 10 or later (64-bit). The client uses the Windows console and Windows DPAPI.
- Go 1.24 or later to build.
- A Mattermost server reachable over https with username and password sign-in. Single sign-on and multi-factor sign-in are not supported yet.

## Build

Install Go 1.24 or later (`winget install GoLang.Go`), open a new terminal, then clone the repository and run:

```
go build -o client.exe ./cmd/client
```

That is all: no other tools or libraries are needed, and the result is `client.exe` in the current folder. This works the same in PowerShell and cmd.exe.

For a smaller binary without local paths embedded (what a release should use), build with:

```
go build -trimpath -ldflags "-s -w -buildid=" -o client.exe ./cmd/client
```

Build releases from a clean checkout of a tagged commit and publish the SHA-256 digest of `client.exe` with it. Do not distribute a binary built from a modified working tree.

## First start

Run `client.exe`. It asks for the server address (https only), then the username and password.

- The session and password are stored encrypted with Windows DPAPI in `%APPDATA%\tc\session.bin`, readable only by your Windows account. The saved password lets the client sign in again when the server session expires. `/set password off` stops saving the password and forgets the copy held in memory, so you are asked for it again when the session expires (or run `/login` yourself). If the saved file cannot be updated the client says so and removes it instead of claiming success. `/logout` deletes the file and asks the server to end the session; it also waits (up to ten seconds) for any sign-in or renewal still in progress so that session is ended too. If the server does not confirm, the client says so and you should revoke the session in your account security settings.
- Settings (theme, editor, sidebar width, last channel per team, typing notices) are plain JSON in `%APPDATA%\tc\settings.json`.
- Set `TC_APPDATA` to use another folder.

## Using it

Press F1 inside the app for the full list. Highlights: Ctrl+G go to a channel, Alt+A next unread, Alt+S previous channel, Ctrl+Up to select a message (reply, edit, thread, react, links, save file), Tab completion, Alt+E emoji picker, `/attach` to send files, drag to highlight and Ctrl+C to copy, click links to open them.

- Unsent text is kept per conversation (marked `*` in the sidebar) for the current run only. A message that could not be sent is kept apart from what you are typing: use `/recover`, `/retry` or `/discard`.
- Typing notices are sent while you type, at most every four seconds. `/typing off` stops them.
- Ctrl+E opens your message in an external editor (`/set editor program`, default notepad). The text is written to a temporary file in your temp folder and removed when the editor closes, and also when you quit or log out. It is never used on the sign-in prompts, and if you change the message while the editor is open the editor text is kept apart instead of replacing it.
- Saved files go to your Downloads folder (or the folder in `TC_DOWNLOADS`) and never overwrite an existing file. Attachments are limited to 100 MB each.
- Lists are limited to the first 200 channel members and the first 100 saved messages.

## Network use

No polling. REST calls happen on your actions and when the client starts or reconnects, plus one websocket for live updates.

## Tests

`go test ./...` runs the offline tests and `go vet ./...` should be clean. The tests also scan the tree for credentials and for comments in Go files. You can add your own private patterns, one regular expression per file, in `.git/info/banned-words` (checked in `.go` files) and `.git/info/private-markers` (checked in every text file), or in the `TC_BANNED_WORDS` and `TC_PRIVATE_MARKERS` environment variables. Invalid patterns are reported without printing them.

The live tests change data on a server, so they only run when you opt in with a disposable server:

```powershell
$env:TC_LIVE_TESTS = "1"
$env:TC_TEST_SERVER = "http://localhost:18065"
$env:TC_TEST_PW_FILE = "path\to\password.txt"
go test ./...
```

They expect users `alice` and `bob` sharing one password on a throwaway server, send and delete posts, change topics and membership, and refuse anything but a loopback address unless it is an https address and `TC_TEST_ALLOW_REMOTE=1` is set. Never point them at a real server.

## Security

See `SECURITY.md`.

## License

MIT. See `LICENSE`.
