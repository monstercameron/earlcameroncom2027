# The private chat

`/chat` is a private assistant built into the site: Earl's own model, Glimmer, behind the blog editor's sign-in. It is off unless a model is configured, and nothing about it is public except canvases and chats the owner chooses to share.

This document says how it is put together and which properties must hold. Server code is in `chat/`, the page in `ui/chat*.go`, and the shapes both sides share in `cards/`.

## Principles

- `/chat` (`ui/chat*.go`, server side in `chat/`): Earl's own model, Glimmer, behind the editor's sign-in. English only, `noindex`. Off unless `GLIMMER_URL` and `GLIMMER_KEY` (or `GLIMMER_KEY_FILE`) are set.
- **The menu links to it only where the owner is signed in.** `OwnerCookie` (`ec_owner`) is a readable hint that follows the session: `OwnerHint` sets or clears it on any page load, in front of the prerendered pages too, and signing in or out does so at once; `siteNav` reads it once the page is live. It opens nothing: `/chat` still needs the session cookie, from the password and authenticator code. The prerendered pages never contain the link.
- **Keep it a page of this site.** No separate app, extra service or other language's runtime for it.
- **The key stays on the server.** Never log it, send it to the client or commit it.
- **Replies belong to the server, not the tab** (`chat/runs.go`). A run writes to SQLite as it goes and any number of tabs follow it through `ChatWatch`, which sends only the blocks that changed. Closing a tab changes nothing.
- Messages are a tree: editing or retrying adds a branch, and nothing is overwritten. A reply is a list of steps: thinking, text, or a tool call with its result.

## Addresses

- **The page's state is its address.** `address` and `nav` in `ui/chat.go` own these parameters, so every view can be linked, reloaded and reached with Back:

| Parameter | Means |
|---|---|
| `c` | The open chat; none is a new one |
| `view` | A panel: `projects`, `project`, `documents`, `skills`, `tasks`, `calendar`, `notebook`, `files`, `memory`, `study`, `search`, `chats`, `settings` |
| `p` | The project whose page is open |
| `m` | The message to scroll to |
| `a`, `v` | The open canvas and its version |
| `k`, `e` | In the notebook: the kind of entry, and the entry |
| `skill` | The skill a new chat starts with |
| `q` | The search |
| `list=hidden` | The chat list is folded away |
| `show=archived` | Archived chats |
| `temp=1` | A temporary chat |
| `mode` | Light or dark, as everywhere |


## Storage and lists

- **Everything is kept on the server**, in SQLite behind the site's own Wire server, so any device shows the same chats and a restart loses nothing but a reply in progress, which is marked. The browser keeps only which parts of the list are folded (`ec-chat-folds`).
- **The chat list** (`ui/chat_side.go`) is three folds: Projects, each a fold with its chats, then Pinned, then Chats. Chats and projects are ordered by hand by dragging, or with Move up and Move down in their menus (`chat/order.go`: `Store.Place`, by fractions, so moving one row changes one row).
- **Long lists are virtual** (`ui/longlist.go`): the conversation, the chat list and Canvases draw only the rows near the screen, measure them, and hold the reader's place. Use it for any new list that can grow without end.
  - A chat opens with its last 12 messages whole (`sentWhole`); older ones come as stubs and `ChatTurns` fetches them when they are near. The chat list comes 100 at a time (`Store.Convs`).
  - A row can be thrown away and drawn again at any time, so keep nothing in it that must last: opened folds are in `c.unfolded`, ratings in `c.turns`.
  - The browser's own find and print see only drawn rows. Print (and Ctrl+P) use `/chat/print`, which has the whole chat.

## Tools, cards and apps

- **Tools** (`chat/tools.go`; each can be switched off in Options): read a web page, search the web (only with `BRAVE_API_KEY`), Wikipedia, weather, exchange rates and time zones (`lookup.go`, no keys), run JavaScript (`code.go`, in goja with no network or disk), make Word, Excel, PowerPoint and PDF files (`office.go`), write and edit documents, small apps, cards, remember, look through past chats, tasks, skills, and whatever MCP connectors offer (`mcp.go`), each of whose tools the owner can allow, be asked about or refuse.
- **Cards** (`cards/`, drawn by `ui/chat_cards.go`): questions to tap, plans to agree to, quizzes, flashcards, recipes, translations. The tool's arguments are checked and tidied by `cards.Parse` on both sides; an answer is an ordinary message.
- **Apps in a reply** (`show_app`, `chat/app.go`): a calculator, form, checklist or the like. It is a canvas of kind `html` whose page loads the kit, `chat/kit/app.js` and `app.css`, which `Runnable` puts in it. The kit gives it the site's looks and works out `data-value` expressions, keeps what is entered, and lets a `<form data-send>` answer in the chat. A page can send a message only while the owner is pressing something in it (`frame/outer.js`); keep that check.

## Writing and replying

- **Tab completion** (`chat/complete.go`, `ui/chat_type.go`): a grey guess at the rest of the message, asked for beside the chat, never part of it. Tab takes it, → takes a word, Esc dismisses it. Glimmer thinks for about 130 tokens even when told not to, so a guess takes 2 to 3 seconds; follow-ups made after each reply give the first ones at once.
- **While a reply is written** (`chat/steer.go`): a message sent meanwhile waits, and can be added to the reply (`Run.steer`; it becomes a `said` step at the next break between calls) or cut in. "Answer now" (`Hurry`) stops the thinking and the tools. `Way` holds how one message is to be answered: research, a long job (45 rounds and a visible list of steps, `plan_work`) or only some sites. A reply that runs out of rounds says so (`Body.Spent`) and offers Carry on.
- **Times:** each of the owner's messages goes to the model with "(Sent …)" in the owner's time zone at its end. Stand-ins must strip it.
- **Chats side by side** (`chat/sides.go`, `ui/chat_sides.go`): `start_chats` splits work into up to six ordinary chats, three answered at a time. The reply waits for their reports, or, with `later`, or when the owner says something meanwhile, they come as a message of their own (`Body.Note` says whose words it is; `Sent` keeps its addresses from counting as the owner's). A side chat can't ask anybody anything or start chats, and is archived when its report is in; `goes_on_with` asks one more, and `project` puts one in another project, unless either of the two keeps to itself. Delete a chat with `Chat.Delete`, not the store's, so that what it began stops. A restart marks them failed and still reports.

## Looking things up

- **Pictures** (`chat/picture.go`) are kept as the model sees them (1568 px) and, when larger, at full size as `Pages[0]`. `look_closer` reads from the full size, and so does `picture()` in run_code.
- **Looking things up without a key** (`chat/sources.go`, `chat/around.go`): news, papers, programmers' questions, books and code; free pictures (Openverse); places with a map. Map squares come from OpenStreetMap through this server (`/chat/tile/…`), so that the reader's browser asks no one else. Requests carry a generic client name, never the owner's.
- **Sites**: `read_page` opens addresses the owner wrote, a search gave, or a list of reference sites (`chat/links.go`); others are asked about, and an answer of "always" is kept in the preferences (`Look["sites"]`).
- **Citing files** (`chat/cited.go`): `[report.pdf, page 3]` in a reply becomes a link when a file of that name was in the message's reach (`FilesFor`). The passage behind it is looked for when the reader asks (`PlaceIn`), and the file opens there.
- **Finding in a chat** (`ui/chat_seek*.go`): Ctrl+Shift+F searches the whole chat on the server, because only the messages near the screen are drawn.

## Calendar, mail and library

- **Calendar and mail** (`chat/google.go`, `ui/chat_agenda*.go`): the owner makes a Google client of their own and signs in under Settings, Calendar and mail; the scopes only read. Client, secret and sign-in are one row of `settings` (`google`), which backups leave out; the page gets `GoogleState` and never the secret. Its tools (`read_calendar`, `search_mail`, `read_mail`) are off in lockdown and for strangers' words (`besideOutside`), and refuse even if they are called without being offered. Mail is other people's words: every result says so. Google only sends people back to `localhost` or an https address, so sign in from one of those.
- **The library** (`chat/papers.go`) is a store of documents on Earl's own computer that is searched by meaning (`RAG_URL` and `RAG_KEY` or `RAG_KEY_FILE`; OpenAI's vector store API). The setting `library` says which document there is which file here. Nothing goes in unless Earl puts it there.
- `tools/qa/almanac` stands in for both (`GOOGLE_STANDIN`, only for tests).

## Notebook

- **What it is** (`chat/notebook*.go`, `cards/entry.go`, `ui/chat_book*.go`): the owner's planner, notes, journal, trips with their itineraries, and phonebook. Every entry is one `cards.Entry`, whatever its kind; `Entry.Fit` checks and tidies it on both sides.
- **It is the owner's own and stays on this server**, so lockdown leaves it on. Runs that answer strangers' words can't reach it (`besideOutside`).
- **An entry is never overwritten blindly.** A save names the version it was made to (`Changed`) and is refused if the entry has changed since. What is deleted can be put back for 30 days.
- **Cards in replies are live** (`ui/chat_bookcard.go`): `show_notebook` and everything Glimmer saves show the entries as they are now, and the owner ticks, adds, edits and deletes there.
- **Pages Glimmer writes** use the notebook through `glimmer.notebook` (`chat/bookpages.go`, `ui/frame/shim.js`, `outer.js`). Only the owner's browser can, each page needs the owner's agreement, and a page that is rewritten by a run without notebook access loses it (`shutBook`). Keep all three.
- **Reminders** ring in every open page, and as notifications on devices that have them on.
- Contacts come and go as vCards (`chat/vcard.go`), plans and trips as iCalendar files.

## Colour

- Each place, card and kind of entry has a colour, always the same (`ui/chat_hue.go`): one of the signature's four, or plum between two of them. An element with `data-hue` sets `--part`, and what draws a splash inside it uses that.
- A colour never says anything that the words don't.

## Speech and sight

- **Speech and sight** (`ui/chat_voice.go`, `chat_sound*.go`, `chat_sight.go`): nothing that is said is recorded on the server unless the owner keeps it.
  - `listen` and `speak` use **Glimmer's own hearing and voice** where `SPEECH_URL` and `SPEECH_KEY` (or `SPEECH_KEY_FILE`) are set and it answers (`chat/speech.go`, `ui/chat_speech*.go`): English to listen to, ten languages to speak. Otherwise, or when it fails, the browser does it, and Glimmer is tried again after a minute. The owner can choose the browser's for either in Settings.
  - Sound goes through this server, at `/chat/speech/…`, because the key must not reach the browser. `hear` is many small requests, one after another, each answered with what was heard; the server keeps the WebSocket to the model.
  - `ui/frame/ear.js` runs beside the microphone (an AudioWorklet can only be JavaScript). `chat/pace.go` changes the speed without the pitch.
  - The listening model is a little behind: half a second of silence goes after what is said, or it leaves out the last word (`hearTail`). Loading a model takes 10 to 30 seconds, and only one of the two is loaded at a time, so the page says "Getting the voice ready".
  - Every message can be read aloud (`ui/chat_aloud.go`). "Read replies aloud" (`Look["aloud"]`, off at first; in Options and Settings) reads a reply while it is written, only in the page that asked for it.
  - Every field for words gets a Dictate button while it has the focus (`ui/chat_field*.go`), so new fields need nothing. It also reaches into the pages of canvases beside the chat, which are of the same origin, but not into a canvas opened in its own tab. Fields for secrets, numbers and addresses are left out in `takesSpeech`.
  - Lockdown leaves it on: like the chat model, it is Earl's own. The browser's speech may send words to its maker, so it is limited then, inside `begin` and `browserSpeak`.
  - Test with `tools/qa/chat/voice.mjs` and `aloud.mjs`, which send real sound around (`tools/qa/parrot` speaks and understands tones); `sound.mjs` is about the browser's own speech.
  - `overheard` tells the page's own voice from the owner's, so that one can interrupt. While it is spoken (`Hint` "voice"), `start_chats` never holds up the talk; what comes by itself, such as a report, waits in `voice.news` for a pause. "Show Glimmer how" (`chat_show.go`) turns pictures of the screen and what is said into a skill. In wasm, read a browser's values with `Truthy()`: `Bool()` panics on `undefined`.
- **Drawing** (`ui/chat_draw*.go`): on a blank sheet or on any picture; the result is an ordinary attachment. It works with the keyboard too.
- **Point, and `look_at_page`** (`chat/look.go`, `ui/frame/look.js`): the owner presses a part of a page to talk about it; Glimmer sees a picture of a page it wrote, drawn by the owner's open browser, so the chat must be open somewhere.

## Connectors, skills and tasks

- **Connectors' own pages** (MCP Apps: `chat/mcpview.go`, `ui/canvas_view.go`, `ui/frame/host.js`, `openai.js`): a connector may show a tool's result in a page. It runs in a sandbox at `/chat/view/{id}` with only the sites its connector declared, may call only that connector's tools, and those follow the owner's allow, ask or refuse. Pages in canvases reach connectors with `glimmer.tool(name, args)`, and the owner is asked once per tool and canvas (`page_tools`).
- **Skills from connectors** (`chat/mcpskills.go`, the MCP skills extension): listed with a connector, fetched only when the owner looks at one, and used only once they add it. What they added is a copy; `Mark` stands for the exact files they saw, so a change at the connector is told, never taken. Every file is checked against its digest. The copy goes with its connector.
- **Tasks with a web address** (`chat/hook.go`): `POST /hook/{token}` runs a task with what was sent. That text is a stranger's, so such a run gets no tools that reach memory, past chats, tasks, skills or connectors, nor does another try at its answer (`Chat.guard`), nor a chat it started; one that can't be traced to its beginning counts as a stranger's. Such words are left out of notes and recaps too (`Message.own`). Keep it so for any new tool that can.
- **Tasks that follow something** (`chat/follow.go`): a task can run when a connector's resource changes. The server keeps a session open for each such task, asks to be told, and looks for itself every ten minutes and whenever a session begins. What changed goes to the model as a stranger's words, with the same guards and the same limits as a web address (`mayRun`).
- Tasks (`tasks.go`) run in the server on the owner's time zone, each in a chat of its own, a new one every time, or, with `here`, the chat it was asked for in. Notifications reach a device with no tab open once it has turned them on (web push, `push.go`, and the service worker).

## Files and documents

- **Archives and documents** (`chat/archive.go`): a zip is one file whose text lists what is in it; pictures inside Word, PowerPoint, Excel and EPUB files come along. A document of another chat is in reach by its ID (`chat/reach.go`), except where past chats aren't.
- **Folders and repositories** are one zip each. The browser packs a folder itself (`ui/chat_folder.go`, no compression); a public Git repository comes as its host's archive (`chat/repo.go`: GitHub, GitLab, Codeberg and Bitbucket only). `read_file` opens one file of any archive by `name.zip/path`. `File.Origin` is where a file was read from; "Update" on a project's file reads it anew.
- **Old and foreign files** (`chat/oldfiles.go`, `textin.go`): .xls, .doc, OpenDocument, e-mails and notebooks are read, and text in other encodings becomes UTF-8. Several photographs become one PDF (`PhotosPDF`).
- **Formulas** (`chat/sheetcalc.go`, `sheetcriteria.go`): excelize works out plain ones; those over ranges, by criteria (`COUNTIF`…) or with `LAMBDA` are worked out here, dependencies first. `sheetgroups.go` has GROUPBY, PIVOTBY and functions as values; `sheetdays.go` reads dates written with strokes (1/5/2026), the day or the month first as the column shows. excelize takes an empty cell to differ from `""`, so `write` puts such comparisons in other words for it. The Excel file always gets the formula as it was typed. excelize can panic, hang or fill the memory on odd arguments: call it only through `ask` and `sheetCalc.alone`, and keep sizes within `sheetlimits.go`, so that one bad formula is an error in its own cell.
- **The owner's files in what Glimmer makes** (`chat/ownfiles.go`): `chatfile:NAME` in a page, drawing or document stands for a file of the chat, and `chatfile:logo` for the logo of the **house style** (`chat/house.go`: colours, fonts, logo and rules in Settings, used by decks, Word, PDF and pages).
- **Slides step by step**: a switch beside Present, kept in the browser, shows a slide's points one at a time; the speaker's window follows.
- **Learning** (`chat/study.go`, `ui/chat_study.go`): flashcards and quizzes remember what was missed; `/chat?view=study` brings cards back when they are due. **Events** (`cards/events.go`) go to a calendar as a file or a link.
- **3D parts** (`chat/part.go`, `chat/kit/part.js`): STL, 3MF and OBJ files are read for their size, volume and whether they are closed, and open as a page that turns, measures, cuts and saves them. A page Glimmer writes gets the same with `glimmerPart`.
- **PowerPoint templates** (`chat/mold.go`): with one in the house style, decks with the theme `house` are saved with its masters, layouts and pictures; its own slides are left out.

## Canvases

- **Canvases** (`chat/canvas.go`, `ui/canvas.go`, `ui/canvas_server.go`) are the documents, drawings, code and web pages Glimmer writes, kept with every version. The owner can view, edit, rename, share and delete them, beside the chat or under Canvases.
  - A canvas's ID is a random UUID and its address, `/canvas/{id}`, which never changes. `access` says who can open it: the owner, anyone with the link (`noindex`), or everyone (indexed and in the sitemap). A canvas that is private or missing gives the same 404.
  - Visitors only ever get the newest version. Older versions, the source and the owner's saved data are the owner's alone; `TestCanvasAccess` checks.
  - A web page runs in a sandbox inside a small page of ours, in the chat (`/embed`) and in its own tab alike. The sandbox has no storage of its own, so `ui/frame/shim.js` gives it a `localStorage`; the page around it (`outer.js`) keeps the contents, on the server for the owner and in the browser for a visitor. The shim also gives it `db`, `glimmer.ask`, `glimmer.send` and `glimmer.submit`, and reports its height and errors.
  - Kinds: Markdown, code, `html`, `react` (compiled by esbuild's Go API, `chat/page.go`), `svg`, `slides`, `sheet` (formulas in `chat/sheet.go`), `diagram` (Mermaid, Vega-Lite). A page can load only the libraries in `public/lib/2`, served at `/canvas/lib/`; use a new number when one changes, because browsers keep them for good (`chat/page.go` names it). With `inline` it shows in the reply.
  - **Whiteboards** (`board`: `chat/board.go`, `ui/canvas_board.go`, `ui/frame/board.js`) are one JSON object to a line: notes, shapes, links and pen strokes. The model writes and edits the same lines.
  - **Changing a page in place** (`chat/touch.go`, `ui/frame/touch.js`, `touchbar.js`): with `?touch=1` the server numbers every element in the source (`Marked`), the page says which number was pressed, and `EditPage` changes that element's words, style or link. What a program in the page makes has no number; its words are changed only if they are in the source once.
  - Our own pages for sheets, decks and boards share `own.js` (questions about what is chosen, pictures of the page) and `snap.js`. Changes wait in line in the browser until the server has them, and what is left when a page closes goes out as one request, `Do: "all"`.
  - Any file that can be opened as a canvas goes through `Open` (`chat/openfile.go`), from the Canvases panel, a file's dialog, or `write_document` with `file`.
  - **Typing code** (`ui/codebox*.go`): a see-through text box on top of the same text coloured by `ui/tint.go`; the two must have the same font, padding and wrapping. `codeKey` is what Tab, Enter and Ctrl+/ do. What was typed and isn't on the server yet is kept in the browser (`keepDraft`), offered when the canvas opens again, and forgotten at sign-out.
  - **Slides and sheets say how they look in lines that begin with `@@`**: `@@ theme`, `@@ layout` and `@@ next` in a deck (`chat/deckedit.go`), `@@ style`, `width`, `freeze`, `chart`, and the rules in `chat/sheetrules.go` (borders, colours that depend on a value, lists to pick from) at the top of a sheet (`chat/sheetedit.go`). PowerPoint, PDF and Excel files follow them, the CSV leaves them out. The owner works on both in place: the page (`ui/canvas_deck.go`, `ui/canvas_sheet.go`, `ui/frame/deck.js`, `sheet.js`, shared parts in `edit.js`) sends one change to `/canvas/{id}/slides` or `/sheet`, the server makes it in the text, and answers with the new page and the old text, for Undo. The model reads and writes the same text.
  - **A page has a database only if Glimmer declares one in it** (`chat/canvasdb.go`): tables and named queries, in `<script type="application/json" id="database">`. The first use makes `data/canvas-data/{id}.db`. Browsers send a query's name and values, never SQL, and a visitor can run only queries marked `"who": "anyone"`. Keep it that way, and keep `fence` and `scanSQL`: they stop a page's SQL from opening another database, such as the one with the owner's sign-in.
  - The chat remembers which canvas was open beside it (`conversations.canvas`).
  - Each version knows the message that wrote it (`canvas_versions.msg_id`), so a canvas links to where it was made and where it last changed.
- **One canvas in several places** (`chat/together.go`): every change the owner makes goes through `Store.EditCanvas` with the text it was made to (`Base`, or a `Stamp` of what the editor showed), and is merged with whatever has come since; sheets merge cell by cell. Each open editor has an ID: its small changes share a version, and another editor's never overwrite it. An undo sends both texts, before and after, so it takes back only its own change. Each change waits in line with the stamp of the text it was made on, and `SheetEdit.moved` finds its cells again if rows went in meanwhile; the line is kept in the browser (`edit.js`) until the server has it. Glimmer's own writing is merged with what the owner did since it last read or wrote the text (`toolSet.knows`, `write`), and it is told what that was. `chat/sheetjoin.go` finds a sheet's rows and columns in a newer text by what they hold (`lineUp`) and joins two people's sheets cell by cell. An editor's further changes, sent before it saw the answer to the first, are made to what that editor has made of the text it was shown (`view` in `chat/deckjoin.go`); decks and boards are joined slide by slide and thing by thing there. The ids of changes are kept in `canvas_edits`, so that one sent twice is made once. Never write a canvas's text past it.
- **Asking on a canvas's own page** (`ui/canvas_ask.go`, `ui/frame/asks.js`): the question is a message in the canvas's chat; the page loads again when the canvas has changed.
- **Sheets from a connector** (`chat/sheetsource.go`): a line `@@ source TOOL ARGS`; the page gets the rows through the same `/tool` door as any page and puts them in place of the last ones (`refill`), so that undo works. The line `@@ sourced A1:C4` remembers where those are.
- **Cells that move** (`chat/cells.go`): notes on cells and a cell's history follow it through inserted, deleted and sorted rows, and through a sheet that Glimmer writes anew (by what the rows hold).
- **Canvases on other sites**: `canvases.sites` are the sites that can frame `/canvas/{id}/embed`. Both the page and the sandbox in it name them in `frame-ancestors`.
- **Changes** (`textdiff.Parts`, `ui/canvas_changes.go`, `chat/redline.go`): any two versions compared, with a button to put back each change; the same as tracked changes in Word, both ways.

## Memory and settings

- **Memory, notes and recaps** (`memory.go`, `recap.go`), **skills** (`skills.go`), **long chats** (`compact.go`: the beginning is summed up when a chat nears the model's limit), **backup** (`backup.go`: everything in one zip, and back).
- **Settings** are changed through `Chat.ChangePrefs`, never by writing a whole `Prefs`. The browser sends what a setting was and what it is now, so two changes made at once are both kept.
- **Signed-in devices** are listed in Settings and can be signed out one by one (`ChatLogins`, `ChatLogout`).
- **Links and other apps**: `/chat?ask=…` writes a message without sending it. `/chat/share` takes what a phone shares, as a draft of its own that the next new chat picks up (`withShared`).
- **Chat titles:** Glimmer names a chat after its first reply, can rename it with `rename_chat`, and does so on request from the chat's menu (`Chat.NewName`). It leaves a title the owner typed alone unless asked (`named`).

## Security and privacy

- **Untrusted text.** What the model writes, and every page, file and tool result it reads, may be hostile.
  - `render.go` shows raw HTML as text, drops unsafe links and loads pictures only from `/chat/file/`; a picture address on another site could carry private text out.
  - `web.go` refuses private and loopback addresses, checked when connecting, so a public name can't lead to the home network.
  - Documents that are web pages run in a sandboxed frame with their own strict policy (`sandboxCSP`): no cookies, no access to the site.
- **Lockdown** (`chat/lockdown.go`): one switch under which nothing leaves this server. Every request for the chats goes through `Chat.gated`; put it around any new HTTP client, and name a new tool that asks outside in `outward`. The browser keeps to it as well: sandboxed pages lose their outside sites (`boxed` in `ui/canvas_frame.go`), and speech uses only voices and recognisers that work on the device (`keepSpeechHere`).
- **Locked chats** open for ten minutes with the password, per session (`ui/chat_lock.go`). Whatever shows a chat's text or files has to check (`openable`, `Conv.Locked`, `Canvas.Hidden`, `filesInReach`): lists, search, events, canvases, exports. A lock covers the chats that it started.
- A model sometimes calls a tool that does not exist, and the gateway ends the reply over it. `Chat.write` takes that turn again with the real names, twice at most. Keep tool names clearly different from each other. A tool that panics fails alone (`toolSet.try`), and work in the background runs in `safely`: a panic there would end the whole site.

## Deleting and sharing

- **Deleting messages** (`chat/cut.go`, `ui/chat_cut.go`): one, several, or from one to the end. `planCut` takes every version of a message, and what followed it then follows what came before, so a chat can have two questions or two replies in a row, or start with a reply; Glimmer copes with all three. The owner is asked whether to keep the canvases those messages made. One that a remaining message made or changed isn't in question, and stays. A document that stays keeps the pages it cites (`canvases.sources`).
- **Public links to a chat** (`/share/{token}`) show a copy made when the link was created. They need no sign-in, are `noindex`, and stop when turned off in Settings or when their chat is deleted.
- **Deleting a chat** also removes its links, search text and any upload nothing else uses (`Store.Delete`). `Store.Tidy` runs hourly for temporary chats and unsent files. Anything new that belongs to a chat must go the same way; `TestDeleteLeavesNothing` checks. The owner chooses whether its canvases go too. When a temporary chat expires, its shared canvases stay and the others go.

## Tests and data

- **Tests:** `go test ./chat ./cards ./ui`, and browser tests in `tools/qa/chat/` against stand-ins: `tools/qa/fakeglimmer` (a model that does what the message says, such as `say hello` or `call NAME JSON`; it speaks and listens too, at the same address) and `tools/qa/fakeconnector` (an MCP server). Run each suite at 1440×900 and 390×844; `BASE` and `COOKIE` say where and as whom. `fw dev` doesn't notice a change to `ui/frame/*.js` alone; touch a Go file in `ui` as well.
- Data is in `data/chat.db`, `data/chat-files/` and `data/canvas-data/`; the `data` volume holds them all.
