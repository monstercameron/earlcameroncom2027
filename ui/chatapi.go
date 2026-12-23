package ui

import (
	"github.com/monstercameron/GoWebFrameWerks/rpc"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// The chat page's procedures. Each one checks the owner's session.
var (
	ChatList      = rpc.Query[ChatListIn, ChatListed](API, "chat.list")
	ChatOpen      = rpc.Query[string, ChatThread](API, "chat.open")
	ChatTurns     = rpc.Query[ChatTurnsIn, []ChatTurn](API, "chat.turns") // messages that were sent as stubs
	ChatUp        = rpc.Query[struct{}, string](API, "chat.up")           // "" when the model answers, else why not
	ChatShelf     = rpc.Query[struct{}, ChatLibrary](API, "chat.shelf")   // everything but the chats
	ChatDoc       = rpc.Query[ChatDocIn, ChatDocument](API, "chat.doc")
	ChatDraft     = rpc.Query[string, ChatUnsent](API, "chat.draft")           // of a chat that hasn't begun
	ChatComplete  = rpc.Action[ChatTyped, string](API, "chat.complete")        // the rest of a message being typed
	ChatInterpret = rpc.Action[ChatInterpretIn, string](API, "chat.interpret") // what was said, in the other language
	ChatIdeas     = rpc.Query[struct{}, []string](API, "chat.ideas")           // to begin a chat with
	ChatParts     = rpc.Query[string, []ChatPart](API, "chat.parts")           // the owner's messages in a chat, to jump to
	ChatFind      = rpc.Query[string, ChatFound](API, "chat.find")             // everything that matches
	ChatWords     = rpc.Query[ChatWordIn, []ChatWordHit](API, "chat.words")    // the messages of one chat with some words

	ChatJoinPhotos = rpc.Action[[]string, ChatFile](API, "chat.joinPhotos") // attached pictures as one PDF
	ChatUseCanvas  = rpc.Action[string, ChatFile](API, "chat.useCanvas")    // a copy of a canvas, to attach
	ChatUseChat    = rpc.Action[string, ChatFile](API, "chat.useChat")      // and one of another chat
	ChatNewDoc     = rpc.Action[ChatNewDocIn, string](API, "chat.newDoc")   // a canvas by the owner; returns its ID
	ChatNote       = rpc.Action[ChatNoteIn, struct{}](API, "chat.note")
	ChatRewrite    = rpc.Action[ChatRewriteIn, struct{}](API, "chat.rewrite") // a passage of a reply
	ChatPreview    = rpc.Action[ChatNewDocIn, string](API, "chat.preview")    // returns the address of a page that runs it
	ChatPeek       = rpc.Query[string, ChatPeeked](API, "chat.peek")          // a file, to look at
	ChatBulk       = rpc.Action[ChatBulkIn, struct{}](API, "chat.bulk")
	ChatUnlock     = rpc.Action[string, struct{}](API, "chat.unlock") // takes the password, or "" to lock up again
	ChatStyleFrom  = rpc.Action[string, string](API, "chat.styleFrom")

	ChatSend    = rpc.Action[ChatSendIn, string](API, "chat.send")   // returns the conversation
	ChatRetry   = rpc.Action[ChatRetryIn, string](API, "chat.retry") // likewise
	ChatBranch  = rpc.Action[string, string](API, "chat.branch")     // likewise
	ChatName    = rpc.Action[string, string](API, "chat.name")       // has Glimmer name the conversation; returns the title
	ChatStop    = rpc.Action[string, struct{}](API, "chat.stop")
	ChatShow    = rpc.Action[string, ChatThread](API, "chat.show") // switch to the branch with this message
	ChatEdit    = rpc.Action[ChatEditIn, struct{}](API, "chat.edit")
	ChatCutting = rpc.Query[ChatCutIn, ChatCutInfo](API, "chat.cutting") // what ChatCut would delete
	ChatCut     = rpc.Action[ChatCutIn, ChatThread](API, "chat.cut")     // deletes messages; returns what is left
	ChatShareOf = rpc.Query[string, ChatShared](API, "chat.shareOf")     // the public copy of a conversation; no Token if there is none
	ChatNoted   = rpc.Action[string, int](API, "chat.noted")             // how many passages of a conversation are in the owner's notes
	ChatShare   = rpc.Action[string, ChatShared](API, "chat.share")      // makes that copy, or brings it up to date
	ChatUnshare = rpc.Action[string, struct{}](API, "chat.unshare")

	ChatSaveProject   = rpc.Action[ChatProject, string](API, "chat.saveProject")
	ChatSaveSkill     = rpc.Action[ChatSkill, string](API, "chat.saveSkill")
	ChatSaveSnippet   = rpc.Action[ChatSnippet, string](API, "chat.saveSnippet")
	ChatSaveHouse     = rpc.Action[ChatHouse, struct{}](API, "chat.saveHouse")
	ChatSavePrefs     = rpc.Action[ChatPrefsEdit, struct{}](API, "chat.savePrefs")
	ChatSaveTask      = rpc.Action[ChatTask, string](API, "chat.saveTask")
	ChatSaveConnector = rpc.Action[ChatConnector, ChatConnected](API, "chat.saveConnector")
	ChatSaveDoc       = rpc.Action[ChatSaveDocIn, int](API, "chat.saveDoc") // returns the version

	ChatAttach = rpc.UploadProc[ChatFile](API, "chat.attach", rpc.WithMaxUploadBytes(50<<20))
	ChatImport = rpc.UploadProc[int](API, "chat.import", rpc.WithMaxUploadBytes(1<<30))

	// ChatWatch follows a reply being written. It ends when the reply does,
	// or at once if none is running.
	ChatWatch = rpc.Stream[string, ChatPatch](API, "chat.watch")

	// ChatEvents tells an open page what changes elsewhere: replies that
	// start and end, chats and canvases changed on another device or by a
	// task.
	ChatEvents = rpc.Stream[struct{}, ChatEvent](API, "chat.events")

	ChatPlace     = rpc.Action[ChatSpot, string](API, "chat.place") // the town there
	ChatSaveDraft = rpc.Action[ChatUnsent, struct{}](API, "chat.saveDraft")
	ChatPushKey   = rpc.Query[struct{}, string](API, "chat.pushKey")
	ChatPush      = rpc.Action[ChatPushIn, struct{}](API, "chat.push") // adds this device, or removes it
)

// ChatEvent says what changed: list, shelf, chat (Conv's messages), start or
// end (a reply in Conv). An empty Kind only keeps the connection open.
type ChatEvent struct {
	Kind   string `json:"kind,omitempty"`
	Conv   string `json:"conv,omitempty"`
	Title  string `json:"title,omitempty"`
	Text   string `json:"text,omitempty"`
	Status string `json:"status,omitempty"`
	Quiet  bool   `json:"quiet,omitempty"` // a task that had nothing new to tell
	Entry  string `json:"entry,omitempty"` // of the notebook, that a reminder is for
	Book   string `json:"book,omitempty"`  // and its kind
}

// ChatWay is how a message is to be answered. The zero value is as usual.
type ChatWay struct {
	Research bool     `json:"research,omitempty"`
	Work     bool     `json:"work,omitempty"`  // a long job, done in many steps
	Sites    []string `json:"sites,omitempty"` // the only ones to look at
}

// ChatSpot is a place on Earth.
type ChatSpot struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// ChatUnsent is a message that hasn't been sent. Key is its conversation, or
// "new" or "new:" and a project's ID.
type ChatUnsent struct {
	Key   string     `json:"key"`
	Text  string     `json:"text,omitempty"`
	Quote string     `json:"quote,omitempty"`
	Files []ChatFile `json:"files,omitempty"`
	ChatWay
}

// ChatWaiting is a message that goes when the reply before it ends.
type ChatWaiting struct {
	Note  string     `json:"note,omitempty"`
	ID    string     `json:"id"`
	Text  string     `json:"text,omitempty"`
	Quote string     `json:"quote,omitempty"`
	Files []ChatFile `json:"files,omitempty"`
	ChatWay
}

// ChatPushIn is a browser's push subscription.
type ChatPushIn struct {
	Endpoint string `json:"endpoint"`
	P256DH   string `json:"p256dh,omitempty"`
	Auth     string `json:"auth,omitempty"`
	Off      bool   `json:"off,omitempty"`
}

// ChatPart is a place in a chat.
type ChatPart struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type ChatInterpretIn struct {
	Text string `json:"text"`
	From string `json:"from"`
	To   string `json:"to"`
}

type ChatWordIn struct {
	Conv string `json:"conv"`
	Text string `json:"text"`
}

// ChatWordHit is a message with the words, and how often it has them.
type ChatWordHit struct {
	ID string `json:"id"`
	N  int    `json:"n"`
}

// ChatFound is what a search of everything finds.
type ChatFound struct {
	Chats    []ChatItem    `json:"chats"` // by title
	Hits     []ChatHit     `json:"hits"`
	Docs     []ChatDocRef  `json:"docs"`
	Projects []ChatProject `json:"projects"`
	Files    []ChatFile    `json:"files"`
	Book     []cards.Entry `json:"book,omitempty"`
}

// ChatHit is a message that matches. Match is between \x02 and \x03.
type ChatHit struct {
	Conv  string `json:"conv"`
	Title string `json:"title"`
	Msg   string `json:"msg"`
	Mine  bool   `json:"mine,omitempty"`
	Match string `json:"match"`
	At    int64  `json:"at"`
}

// ChatBulkIn does one thing to many chats: delete, archive, unarchive, move
// (to the project Value), pin, unpin or read.
type ChatBulkIn struct {
	IDs   []string `json:"ids"`
	Do    string   `json:"do"`
	Value string   `json:"value,omitempty"`
}

type ChatListIn struct {
	Q        string `json:"q,omitempty"`
	Project  string `json:"project,omitempty"`
	Archived bool   `json:"archived,omitempty"`
	Locked   bool   `json:"locked,omitempty"`
	Loose    bool   `json:"loose,omitempty"`  // those outside a project, and the pinned ones
	Placed   bool   `json:"placed,omitempty"` // in the order they have in their project
	After    string `json:"after,omitempty"`  // the last chat of the page before
	Limit    int    `json:"limit,omitempty"`
}

// ChatListed is a page of the list.
type ChatListed struct {
	Items []ChatItem `json:"items"`
	More  bool       `json:"more,omitempty"`
}

type ChatTurnsIn struct {
	Conv string   `json:"conv"`
	IDs  []string `json:"ids"`
}

// ChatItem is a conversation in the list.
type ChatItem struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Pinned   bool   `json:"pinned,omitempty"`
	Archived bool   `json:"archived,omitempty"`
	Unread   bool   `json:"unread,omitempty"`
	Running  bool   `json:"running,omitempty"`
	Locked   bool   `json:"locked,omitempty"`
	Project  string `json:"project,omitempty"`
	At       int64  `json:"at"` // unix seconds
}

// ChatThread is the branch of a conversation on screen.
type ChatThread struct {
	ChatItem
	Effort string       `json:"effort,omitempty"`
	Skill  string       `json:"skill,omitempty"` // the skills in use, with commas between
	Style  string       `json:"style,omitempty"`
	Off    []string     `json:"off,omitempty"` // tools switched off
	Temp   bool         `json:"temp,omitempty"`
	Turns  []ChatTurn   `json:"turns"`
	Docs   []ChatDocRef `json:"docs,omitempty"`
	Canvas string       `json:"canvas,omitempty"` // the one it was last read with

	Queue []ChatWaiting `json:"queue,omitempty"`
	Draft ChatUnsent    `json:"draft"`
	By    *ChatSide     `json:"by,omitempty"` // the chat that began this one
}

// ChatTurn is one message. Text is as written, to edit or copy. Older
// messages of a long chat first come as stubs, with only their length.
type ChatTurn struct {
	Stub   int    `json:"stub,omitempty"` // its length, when that is all there is
	ID     string `json:"id"`
	Parent string `json:"parent,omitempty"`
	Mine   bool   `json:"mine,omitempty"`
	Note   string `json:"note,omitempty"` // whose words these are, if not the owner's
	Text   string `json:"text,omitempty"`
	Quote  string `json:"quote,omitempty"`
	ChatWay
	Files  []ChatFile `json:"files,omitempty"`
	Steps  []ChatStep `json:"steps,omitempty"`
	Status string     `json:"status"` // done, running, stopped or failed
	Error  string     `json:"error,omitempty"`
	Cut    bool       `json:"cut,omitempty"`
	Spent  bool       `json:"spent,omitempty"` // it ran out of steps
	Rating int        `json:"rating,omitempty"`
	Tokens int        `json:"tokens,omitempty"`
	MS     int64      `json:"ms,omitempty"`
	N      int        `json:"n"` // which version this is, from 1
	Of     int        `json:"of"`
	Prev   string     `json:"prev,omitempty"`
	Next   string     `json:"next,omitempty"`
	At     int64      `json:"at,omitempty"`    // unix seconds
	Ideas  []string   `json:"ideas,omitempty"` // what could be said next
	Used   *ChatUsed  `json:"used,omitempty"`
	drawn  int        // times it was changed on this page
}

// ChatStep is a stretch of thinking (Text), of the answer (Blocks, safe
// HTML), a tool call, or a note about the reply (Text).
type ChatStep struct {
	Kind   string     `json:"kind"` // think, text, tool, note or said
	Text   string     `json:"text,omitempty"`
	Blocks []string   `json:"blocks,omitempty"`
	MS     int64      `json:"ms,omitempty"`
	Tool   *ChatTool  `json:"tool,omitempty"`
	Files  []ChatFile `json:"files,omitempty"` // with what was said
}

// ChatTool is what a tool did.
type ChatTool struct {
	ID      string       `json:"id,omitempty"`
	Name    string       `json:"name"`
	Label   string       `json:"label"`
	Status  string       `json:"status"`         // writing, running, asking, done or failed
	Data    string       `json:"data,omitempty"` // a card, as JSON (see the cards package)
	In      string       `json:"in,omitempty"`
	Out     string       `json:"out,omitempty"`
	Sources []ChatSource `json:"sources,omitempty"`
	Files   []ChatFile   `json:"files,omitempty"`
	Charts  []*BlogChart `json:"charts,omitempty"`
	Inline  bool         `json:"inline,omitempty"` // what is being written goes in the reply
	Doc     *ChatDocRef  `json:"doc,omitempty"`
	View    string       `json:"view,omitempty"` // a connector's page about it
}

type ChatSource struct {
	N     int    `json:"n"`
	URL   string `json:"url"`
	Title string `json:"title"`
	Site  string `json:"site"`
	Text  string `json:"text,omitempty"` // the passage found
	Date  string `json:"date,omitempty"`
}

// ChatPatch brings a running reply up to date. It is about step Step: its
// blocks from From on are replaced, Think is added to its text, or Tool is
// set. The last patch carries the finished turn instead.
type ChatPatch struct {
	Step   int        `json:"step"`
	Kind   string     `json:"kind,omitempty"`
	From   int        `json:"from,omitempty"`
	Blocks []string   `json:"blocks,omitempty"`
	Think  string     `json:"think,omitempty"`
	MS     int64      `json:"ms,omitempty"`
	Tool   *ChatTool  `json:"tool,omitempty"`
	Files  []ChatFile `json:"files,omitempty"`
	Title  string     `json:"title,omitempty"`
	Done   *ChatTurn  `json:"done,omitempty"`

	// A tool call as the model writes it: Add is added to the code or the
	// text of a document, unless Draft gives its title and kind anew.
	Draft *ChatWriting `json:"draft,omitempty"`
	Add   string       `json:"add,omitempty"`

	// Something that happened elsewhere. A page that watches a reply doesn't
	// follow ChatEvents too: over HTTP/1.1 a browser opens six connections
	// to a site at most, for all its tabs together.
	Event *ChatEvent `json:"event,omitempty"`
}

// ChatWriting is a document that is being written.
type ChatWriting struct {
	Title  string `json:"title"`
	Kind   string `json:"kind"`
	Inline bool   `json:"inline,omitempty"`
}

// ChatFile is an attachment or a file a tool made.
type ChatFile struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image bool   `json:"image,omitempty"`
	Size  int64  `json:"size"`
	From  string `json:"from,omitempty"` // the address it was read from
}

type ChatSendIn struct {
	Conv   string   `json:"conv,omitempty"`
	Parent string   `json:"parent,omitempty"` // the message this follows
	Text   string   `json:"text"`
	Quote  string   `json:"quote,omitempty"`
	Files  []string `json:"files,omitempty"`
	ChatWay
	Effort   string   `json:"effort"`
	Style    string   `json:"style,omitempty"`
	Off      []string `json:"off,omitempty"`
	Skill    string   `json:"skill,omitempty"`
	Queue    bool     `json:"queue,omitempty"`    // wait if a reply is running
	Project  string   `json:"project,omitempty"`  // for a new conversation
	Temp     bool     `json:"temp,omitempty"`     // likewise
	Personal bool     `json:"personal,omitempty"` // a temporary chat that may use what Glimmer knows
	Hint     string   `json:"hint,omitempty"`     // voice, when it will be read out
	TZ       string   `json:"tz,omitempty"`       // where the owner is
}

// ChatCutIn names messages to delete, with every version of them, or the
// whole chat when there are none. Canvases says to delete the ones they made.
type ChatCutIn struct {
	Conv     string   `json:"conv"`
	IDs      []string `json:"ids,omitempty"`
	Canvases bool     `json:"canvases,omitempty"`
}

type ChatCutInfo struct {
	Messages int          `json:"messages"`
	Versions int          `json:"versions,omitempty"` // other versions, which go too
	Canvases []ChatDocRef `json:"canvases,omitempty"`
	Links    int          `json:"links,omitempty"` // public copies of the chat
}

type ChatRetryIn struct {
	Reply  string   `json:"reply"`
	Effort string   `json:"effort"`
	Style  string   `json:"style,omitempty"`
	Off    []string `json:"off,omitempty"`
	Skill  string   `json:"skill,omitempty"`
	Hint   string   `json:"hint,omitempty"` // longer, shorter, simpler, search or tools (without them)
}

// ChatEditIn changes one thing: Do is rename, pin, archive, move, read,
// or rate for a chat (or a message, to rate), remove for something on the
// shelf, whose kind is Value, put to add a file to the project or skill in
// Value, skill to let Glimmer pick one up by itself, or rule for a
// connector's tool.
type ChatEditIn struct {
	Do    string `json:"do"`
	ID    string `json:"id"`
	Value string `json:"value,omitempty"`
	By    string `json:"by,omitempty"` // for place: "before:" or "after:" and an ID
	On    bool   `json:"on,omitempty"`
}

// ChatDocIn names a canvas, at a version or (0) its newest.
type ChatDocIn struct {
	ID string `json:"id"`
	N  int    `json:"n,omitempty"`
}

// ChatDocRef is a canvas. ID is a UUID and its address, /canvas/<ID>.
type ChatDocRef struct {
	ID     string `json:"id"`
	Conv   string `json:"conv,omitempty"` // "" once the chat is gone
	Title  string `json:"title"`
	Kind   string `json:"kind"`             // markdown, code, html or svg
	Access string `json:"access,omitempty"` // who can open the address: "" the owner, link or public
	N      int    `json:"n"`
	At     int64  `json:"at,omitempty"`
	Made   string `json:"made,omitempty"`   // the message that made it, "" once deleted
	Edited string `json:"edited,omitempty"` // and the one that changed it last
	In     string `json:"in,omitempty"`     // the chat that one is in
	Pinned bool   `json:"pinned,omitempty"`
	Inline bool   `json:"inline,omitempty"` // it shows in the reply that made it

	Project string `json:"project,omitempty"` // its chat's
}

// ChatNewDocIn is a canvas to make: a copy of From, or the rest.
type ChatNewDocIn struct {
	Conv    string `json:"conv,omitempty"`
	From    string `json:"from,omitempty"` // a canvas to copy
	File    string `json:"file,omitempty"` // or a file to open
	Title   string `json:"title,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Lang    string `json:"lang,omitempty"`
	Content string `json:"content,omitempty"`
}

// ChatRemark is a note on a passage of a canvas.
type ChatRemark struct {
	ID    string `json:"id"`
	Mine  bool   `json:"mine,omitempty"`
	Quote string `json:"quote,omitempty"`
	Text  string `json:"text"`
	Done  bool   `json:"done,omitempty"`
	At    int64  `json:"at"`
}

// ChatNoteIn adds a note to a canvas, or does something to one: Do is add,
// done, open or delete.
type ChatNoteIn struct {
	Do     string `json:"do"`
	Canvas string `json:"canvas"`
	ID     string `json:"id,omitempty"`
	Quote  string `json:"quote,omitempty"`
	Text   string `json:"text,omitempty"`
}

type ChatRewriteIn struct {
	ID  string `json:"id"` // the message
	Old string `json:"old"`
	New string `json:"new"`
}

// ChatPeeked is a file as safe HTML, or as a number of pages, whose pictures
// are at /chat/page/<file>/<n>.
type ChatPeeked struct {
	Blocks []string `json:"blocks,omitempty"`
	Pages  int      `json:"pages,omitempty"`
}

type ChatDocument struct {
	ChatDocRef
	Of      int          `json:"of"`
	Lang    string       `json:"lang,omitempty"`
	Content string       `json:"content"`
	Blocks  []string     `json:"blocks,omitempty"`
	Parts   []string     `json:"parts,omitempty"` // the Markdown of each block
	Notes   []ChatRemark `json:"notes,omitempty"`
	Carries []string     `json:"carries,omitempty"` // the owner's files that are inside it
	Data    bool         `json:"data,omitempty"`    // a page with a database of its own
	Anyone  []string     `json:"anyone,omitempty"`  // the queries on it a visitor can run
	By      string       `json:"by,omitempty"`      // the editor that changed it last
	Sites   string       `json:"sites,omitempty"`   // other sites that can show it
}

type ChatSaveDocIn struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	Amend   bool   `json:"amend,omitempty"` // change the owner's newest version instead of adding one
	N       int    `json:"n,omitempty"`     // the version that was edited, and its text:
	Base    string `json:"base,omitempty"`  // what has changed since is kept
	Edit    string `json:"edit,omitempty"`  // the editor it was made in, for Amend
	Once    string `json:"once,omitempty"`  // stands for this save, which can be sent twice
}

// ChatLibrary is everything the panels show.
type ChatLibrary struct {
	Projects   []ChatProject   `json:"projects"`
	Skills     []ChatSkill     `json:"skills"`
	Styles     []ChatSnippet   `json:"styles"`
	Prompts    []ChatSnippet   `json:"prompts"`
	Memories   []ChatSnippet   `json:"memories"`
	Tasks      []ChatTask      `json:"tasks"`
	Connectors []ChatConnector `json:"connectors"`
	Docs       []ChatDocRef    `json:"docs"`
	Shares     []ChatShared    `json:"shares"`
	Tools      []ChatToolInfo  `json:"tools"`
	Days       []ChatDay       `json:"days"`
	Prefs      ChatPrefs       `json:"prefs"`
	House      ChatHouse       `json:"house"`
	Speech     ChatSpeech      `json:"speech,omitzero"`
	Google     ChatGoogle      `json:"google,omitzero"`
	Book       int64           `json:"book,omitempty"`     // another number whenever the notebook has changed
	Papers     bool            `json:"papers,omitempty"`   // there is a library to put documents in
	Decks      int             `json:"decks,omitempty"`    // of flashcards being learned
	Locked     int             `json:"locked,omitempty"`   // how many chats are locked
	Unlocked   bool            `json:"unlocked,omitempty"` // and can be opened for now
	Search     bool            `json:"search"`             // web search has a key
	Model      string          `json:"model"`
}

// ChatSpeech is what Glimmer's own voice and hearing can do now.
type ChatSpeech struct {
	Has    bool     `json:"has,omitempty"`    // it is set up
	On     bool     `json:"on,omitempty"`     // and answers
	Voices []string `json:"voices,omitempty"` // the names it speaks with
	Langs  []string `json:"langs,omitempty"`  // that it can read out, two letters each
}

type ChatProject struct {
	ID           string     `json:"id,omitempty"`
	Name         string     `json:"name"`
	Instructions string     `json:"instructions"`
	About        string     `json:"about,omitempty"`
	Icon         string     `json:"icon,omitempty"` // an emoji
	Hue          string     `json:"hue,omitempty"`  // cobalt, emerald, red or yellow
	Pinned       bool       `json:"pinned,omitempty"`
	Archived     bool       `json:"archived,omitempty"`
	Alone        bool       `json:"alone,omitempty"` // it has its own memories
	Files        []ChatFile `json:"files,omitempty"`
	Chats        int        `json:"chats,omitempty"`
}

type ChatSkill struct {
	ID           string     `json:"id,omitempty"`
	Name         string     `json:"name"`
	About        string     `json:"about"`
	Instructions string     `json:"instructions"`
	Starters     []string   `json:"starters,omitempty"`
	Files        []ChatFile `json:"files,omitempty"`
	Effort       string     `json:"effort,omitempty"` // "" leaves it as it is
	Off          []string   `json:"off,omitempty"`    // tools it turns off
	Asked        bool       `json:"asked,omitempty"`  // only when the owner asks for it; Glimmer doesn't pick it up by itself
}

// ChatSnippet is a writing style, a saved prompt or a memory.
type ChatSnippet struct {
	Kind string `json:"kind,omitempty"` // style, prompt or memory
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	Text string `json:"text"`

	Project string `json:"project,omitempty"` // the one that keeps a memory to itself
}

type ChatPrefs struct {
	About   string            `json:"about"`
	Respond string            `json:"respond"`
	Memory  bool              `json:"memory"`
	Nick    string            `json:"nick,omitempty"`
	Work    string            `json:"work,omitempty"`
	Tone    string            `json:"tone,omitempty"`
	Warm    int               `json:"warm,omitempty"` // -1 less, 1 more; likewise below
	Eager   int               `json:"eager,omitempty"`
	Lists   int               `json:"lists,omitempty"`
	Emoji   int               `json:"emoji,omitempty"`
	NoIdeas bool              `json:"noIdeas,omitempty"`
	NoNotes bool              `json:"noNotes,omitempty"` // don't gather notes from the chats
	NoRecap bool              `json:"noRecap,omitempty"`
	Shut    bool              `json:"shut,omitempty"`  // lockdown: no web and no connectors, in any chat
	Quiet   string            `json:"quiet,omitempty"` // hours without notifications, as 22:00-07:00
	Place   string            `json:"place,omitempty"` // where they are
	Look    map[string]string `json:"look,omitempty"`  // font, size, accent, voice, speed, breaks and say
}

// ChatPrefsEdit is a change to them: only what differs between the two.
type ChatPrefsEdit struct {
	Was ChatPrefs `json:"was"`
	Now ChatPrefs `json:"now"`
}

type ChatTask struct {
	ID      string `json:"id,omitempty"`
	Title   string `json:"title"`
	Prompt  string `json:"prompt"`
	Every   string `json:"every"` // once, hour, day, weekday, week, month or year
	Minute  int    `json:"minute"`
	Weekday int    `json:"weekday"`
	TZ      string `json:"tz"`
	On      bool   `json:"on"`
	Conv    string `json:"conv,omitempty"`
	Next    int64  `json:"next,omitempty"`    // 0 when it is over
	When    string `json:"when,omitempty"`    // in words
	Now     bool   `json:"now,omitempty"`     // also run it now
	Trouble string `json:"trouble,omitempty"` // with what it follows
	ChatTaskOpts
}

type ChatConnector struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	URL  string `json:"url"`
	Auth string `json:"auth,omitempty"` // only ever sent to the server, like the two below
	On   bool   `json:"on"`

	Client  string            `json:"client,omitempty"` // for its sign-in, if it doesn't give one out
	Secret  string            `json:"secret,omitempty"`
	Headers map[string]string `json:"headers,omitempty"` // to the page without their values; an empty one is kept

	HasAuth bool                 `json:"hasAuth,omitempty"`
	Signed  bool                 `json:"signed,omitempty"` // the owner is signed in to it
	Data    bool                 `json:"data,omitempty"`   // it has files to attach
	Tools   []ChatConnTool       `json:"tools,omitempty"`
	Prompts []ChatConnPromptInfo `json:"prompts,omitempty"`
	Skills  []ChatConnSkill      `json:"skills,omitempty"`
}

type ChatShared struct {
	Token string `json:"token"`
	Title string `json:"title"`
	At    int64  `json:"at"`
	Old   bool   `json:"old,omitempty"` // the chat has gone on since
}

type ChatToolInfo struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	About string `json:"about"`
}

type ChatDay struct {
	Day    string `json:"day"`
	Runs   int    `json:"runs"`
	Read   int    `json:"read"`
	Wrote  int    `json:"wrote"`
	Millis int64  `json:"ms"`
}
