package ui

import (
	"github.com/monstercameron/GoWebFrameWerks/rpc"

	"github.com/monstercameron/earlcameroncom2027/cards"
)

// More of the chat page's procedures: answers to a waiting reply, memory,
// the runs of a task, connectors, stored files and links.
var (
	ChatAnswer = rpc.Action[ChatAnswerIn, struct{}](API, "chat.answer") // to a tool that asked the owner something

	ChatMind     = rpc.Query[string, ChatMemory](API, "chat.mind")          // what Glimmer knows; takes a project, or ""
	ChatSaveMind = rpc.Action[ChatMindIn, ChatMemory](API, "chat.saveMind") // its notes
	ChatLearn    = rpc.Action[ChatMindIn, int](API, "chat.learn")           // memories from a list; returns how many were new
	ChatRecap    = rpc.Action[struct{}, string](API, "chat.recap")          // of this month so far; returns the chat

	ChatLogins = rpc.Query[struct{}, []ChatLogin](API, "chat.logins") // where the owner is signed in
	ChatTries  = rpc.Query[struct{}, []ChatTry](API, "chat.tries")    // who signed in, or tried to
	ChatLogout = rpc.Action[string, struct{}](API, "chat.logout")     // takes one of them, or "" for all the others

	ChatSides     = rpc.Query[string, []ChatSide](API, "chat.sides") // chats that a reply began together
	ChatStopSides = rpc.Action[string, struct{}](API, "chat.stopSides")
	ChatStudies   = rpc.Query[struct{}, []ChatStudy](API, "chat.studies") // what the owner is learning
	ChatMarkCard  = rpc.Action[ChatMarkIn, ChatStudy](API, "chat.markCard")
	ChatStudyFix  = rpc.Action[ChatStudyFixIn, struct{}](API, "chat.studyFix") // changes a card, or removes it or the deck

	ChatAgenda     = rpc.Query[ChatAgendaIn, ChatAgendaOut](API, "chat.agenda") // what is in the owner's calendars
	ChatSaveGoogle = rpc.Action[ChatGoogleIn, struct{}](API, "chat.saveGoogle")
	ChatGoogleTo   = rpc.Action[string, string](API, "chat.googleTo") // the page to sign in at, for this site's origin
	ChatGoogleOut  = rpc.Action[struct{}, struct{}](API, "chat.googleOut")
	ChatPapers     = rpc.Query[struct{}, []ChatPaper](API, "chat.papers") // what is in the library
	ChatFixPaper   = rpc.Action[ChatPaperFix, struct{}](API, "chat.fixPaper")

	ChatBook      = rpc.Query[ChatBookIn, []cards.Entry](API, "chat.book")      // what is in the notebook, with long texts cut
	ChatBookPage  = rpc.Query[ChatBookAt, ChatBookPaper](API, "chat.bookPage")  // one entry whole
	ChatSaveEntry = rpc.Action[cards.Entry, cards.Entry](API, "chat.saveEntry") // a new one if it has no id
	ChatBookDo    = rpc.Action[ChatBookDoIn, cards.Entry](API, "chat.bookDo")
	ChatAddPeople = rpc.Action[string, ChatAdded](API, "chat.addPeople")       // takes a .vcf file
	ChatBookFile  = rpc.Query[ChatBookAt, ChatBookSaved](API, "chat.bookFile") // an entry, or all of a kind, for other programs

	ChatRuns = rpc.Query[string, []ChatTaskRun](API, "chat.runs")

	ChatConnect    = rpc.Action[string, ChatConnected](API, "chat.connect") // looks over a saved connector
	ChatSignIn     = rpc.Action[ChatSignInIn, string](API, "chat.signIn")   // returns the page to open, or "" if none is needed
	ChatConnPrompt = rpc.Action[ChatConnAsk, string](API, "chat.connPrompt")
	ChatConnItems  = rpc.Query[string, []ChatConnItem](API, "chat.connItems")
	ChatFollow     = rpc.Action[ChatFollowIn, struct{}](API, "chat.follow")
	ChatConnFile   = rpc.Action[ChatConnAsk, ChatFile](API, "chat.connFile")
	ChatTakeSkill  = rpc.Action[ChatSkillAsk, ChatSkillSeen](API, "chat.takeSkill") // look at a connector's skill, or add it

	ChatStored     = rpc.Query[ChatStoredIn, ChatStoredList](API, "chat.stored") // every file there is
	ChatKeepSource = rpc.Action[ChatSourceIn, ChatFile](API, "chat.keepSource")  // a text, in a project
	ChatSkillsFrom = rpc.UploadProc[[]string](API, "chat.importSkills", rpc.WithMaxUploadBytes(50<<20))

	ChatLink  = rpc.Query[string, ChatLinked](API, "chat.link")       // what a link leads to
	ChatCited = rpc.Query[ChatPlaceIn, ChatPlaced](API, "chat.cited") // where a file says something
)

// ChatBookIn picks entries of the notebook.
type ChatBookIn struct {
	Kinds []string `json:"kinds,omitempty"`
	IDs   []string `json:"ids,omitempty"`
	Q     string   `json:"q,omitempty"`
	List  string   `json:"list,omitempty"`
	Tag   string   `json:"tag,omitempty"`
	From  string   `json:"from,omitempty"` // days
	To    string   `json:"to,omitempty"`
	Done  bool     `json:"done,omitempty"` // to-dos that are done as well
	Gone  bool     `json:"gone,omitempty"` // only what was deleted
}

// ChatBookAt is an entry by its id, a day of the journal, or all of a kind.
type ChatBookAt struct {
	ID   string `json:"id,omitempty"`
	Day  string `json:"day,omitempty"`
	Kind string `json:"kind,omitempty"`
}

// ChatBookPaper is an entry as it is read.
type ChatBookPaper struct {
	Entry  cards.Entry   `json:"entry"` // without an id if the day has no page
	Blocks []string      `json:"blocks,omitempty"`
	Beside []cards.Entry `json:"beside,omitempty"` // what to pack for a trip; the same day in other years
}

// ChatBookDoIn does one thing to an entry: tick, untick, pin, unpin, delete,
// back or erase.
type ChatBookDoIn struct {
	ID string `json:"id"`
	Do string `json:"do"`
}

type ChatAdded struct {
	New int `json:"new"`
	Had int `json:"had"` // were there already
}

type ChatBookSaved struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Text string `json:"text"`
}

// ChatGoogle is what the page may know of the owner's Google account.
type ChatGoogle struct {
	Client   string `json:"client,omitempty"`
	Email    string `json:"email,omitempty"`
	Ready    bool   `json:"ready,omitempty"` // there is a client to sign in to
	Mail     bool   `json:"mail,omitempty"`  // what can be read
	Calendar bool   `json:"calendar,omitempty"`
	Ended    bool   `json:"ended,omitempty"` // it was signed in, and has to be again
}

type ChatGoogleIn struct {
	Client string `json:"client"`
	Secret string `json:"secret"`
}

// ChatAgendaIn asks for days, 2027-01-05, in a time zone.
type ChatAgendaIn struct {
	From string `json:"from"`
	To   string `json:"to"`
	TZ   string `json:"tz"`
}

type ChatAgendaOut struct {
	cards.Agenda
	Problem string `json:"problem,omitempty"` // why something may be missing
}

// ChatPaper is a document in the library.
type ChatPaper struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	URL   string `json:"url"`
	State string `json:"state"` // in_progress, completed or failed
	Why   string `json:"why,omitempty"`
}

// ChatPaperFix puts a stored file in, or takes a document out.
type ChatPaperFix struct {
	Add  string `json:"add,omitempty"`
	Drop string `json:"drop,omitempty"`
}

// ChatStudy is a deck of cards that come back when it is time for them.
type ChatStudy struct {
	ID    string          `json:"id"`
	Title string          `json:"title"`
	Conv  string          `json:"conv,omitempty"`
	Cards []ChatStudyCard `json:"cards"`
	New   bool            `json:"new,omitempty"` // it was begun just now
}

type ChatStudyCard struct {
	cards.Flash
	Due    int64 `json:"due,omitempty"` // Unix seconds; 0 before it is first seen
	Firm   bool  `json:"firm,omitempty"`
	Missed int   `json:"missed,omitempty"`
}

// ChatMarkIn says whether the owner knew some cards of the deck with that
// title, which has these cards.
type ChatMarkIn struct {
	Title  string        `json:"title"`
	Conv   string        `json:"conv,omitempty"`
	Cards  []cards.Flash `json:"cards,omitempty"`
	Fronts []string      `json:"fronts"`
	Knew   bool          `json:"knew,omitempty"`
}

// ChatStudyFixIn changes the card with that front, or adds one when Front is
// "". Without To the card goes, and without either the whole deck.
type ChatStudyFixIn struct {
	Deck  string       `json:"deck"`
	Front string       `json:"front,omitempty"`
	To    *cards.Flash `json:"to,omitempty"`
}

type ChatAnswerIn struct {
	Conv  string `json:"conv"`
	Call  string `json:"call"`
	Value string `json:"value"`
}

// ChatUsed is what a reply had to go on.
type ChatUsed struct {
	About    bool           `json:"about,omitempty"`
	Memories int            `json:"memories,omitempty"`
	Facts    []ChatUsedFact `json:"facts,omitempty"` // those that fit what was said
	Digest   bool           `json:"digest,omitempty"`
	Brief    bool           `json:"brief,omitempty"` // the start of a long chat, summed up
	Full     int            `json:"full,omitempty"`  // of what can be read at once, in percent
	Style    string         `json:"style,omitempty"`
	Project  string         `json:"project,omitempty"`
	Skills   []string       `json:"skills,omitempty"`
	Files    []string       `json:"files,omitempty"`
}

type ChatUsedFact struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type ChatMemory struct {
	Notes string             `json:"notes"`
	At    int64              `json:"at,omitempty"`
	Owner bool               `json:"owner,omitempty"` // the owner corrected the notes
	Facts []ChatSnippet      `json:"facts"`
	Log   []ChatMemoryChange `json:"log"`
}

type ChatMemoryChange struct {
	ID   int64  `json:"id"`
	What string `json:"what"` // added, changed or deleted
	Was  string `json:"was,omitempty"`
	Text string `json:"text,omitempty"`
	Mine bool   `json:"mine,omitempty"`
	At   int64  `json:"at"`
}

// ChatMindIn is the notes as the owner wants them, or with Write a wish to
// have them written anew.
type ChatMindIn struct {
	Project string `json:"project,omitempty"`
	Text    string `json:"text,omitempty"`
	Write   bool   `json:"write,omitempty"`
}

// ChatFollowIn has a task run when a connector's thing changes; without a
// connector it stops that.
type ChatFollowIn struct {
	Task string `json:"task"`
	Conn string `json:"conn,omitempty"`
	URI  string `json:"uri,omitempty"`
	Name string `json:"name,omitempty"`
}

// ChatTaskOpts is what else a task is set to; the fields are the chat
// package's TaskOpts.
type ChatTaskOpts struct {
	Date     string   `json:"date,omitempty"`
	Day      int      `json:"day,omitempty"`
	Days     []int    `json:"days,omitempty"`
	Step     int      `json:"step,omitempty"`
	Ends     string   `json:"ends,omitempty"`
	Times    int      `json:"times,omitempty"`
	Watch    bool     `json:"watch,omitempty"`
	Fresh    bool     `json:"fresh,omitempty"`
	Research bool     `json:"research,omitempty"`
	Effort   string   `json:"effort,omitempty"`
	Project  string   `json:"project,omitempty"`
	Skills   []string `json:"skills,omitempty"`
	Hook     string   `json:"hook,omitempty"` // the secret end of its web address
	Open     bool     `json:"open,omitempty"` // connectors, and what is about the owner, are there for runs that something outside starts

	Conn      string `json:"conn,omitempty"` // it also runs when this thing of a connector changes
	Thing     string `json:"thing,omitempty"`
	ThingName string `json:"thingName,omitempty"`
}

// ChatLogin is a device that is signed in.
// ChatTry is a time that someone signed in, or couldn't.
type ChatTry struct {
	At   int64  `json:"at"`
	OK   bool   `json:"ok,omitempty"`
	Name string `json:"name"`
}

type ChatLogin struct {
	ID    string `json:"id"`
	Name  string `json:"name"` // such as Chrome on Android
	Since int64  `json:"since"`
	Seen  int64  `json:"seen"`
	Mine  bool   `json:"mine,omitempty"`
}

type ChatTaskRun struct {
	ID     string `json:"id"`
	Conv   string `json:"conv,omitempty"`
	Msg    string `json:"msg,omitempty"`
	Status string `json:"status"` // running, done, failed or quiet
	Note   string `json:"note,omitempty"`
	At     int64  `json:"at"`
}

// ChatConnected is how looking over a connector went.
type ChatConnected struct {
	ID      string   `json:"id"`
	Tools   []string `json:"tools,omitempty"`
	SignIn  bool     `json:"signIn,omitempty"`  // the owner has to sign in to it first
	Problem string   `json:"problem,omitempty"` // or it didn't answer
}

type ChatSignInIn struct {
	ID     string `json:"id"`
	Origin string `json:"origin"` // of this site, as the browser sees it
}

// ChatConnAsk names a connector's prompt, with its blanks filled in, or one
// of its files.
type ChatConnAsk struct {
	ID   string            `json:"id"`
	Name string            `json:"name"`
	URI  string            `json:"uri,omitempty"`
	Args map[string]string `json:"args,omitempty"`
}

// ChatConnSkill is a skill that a connector offers.
type ChatConnSkill struct {
	Name  string `json:"name"`
	About string `json:"about,omitempty"`
	URI   string `json:"uri"`
	Have  string `json:"have,omitempty"` // yes, or old if it has changed since it was added
}

// ChatSide is a chat that a reply began, or the chat that began one.
type ChatSide struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status,omitempty"` // waiting, running, done, failed or stopped
	Note   string `json:"note,omitempty"`   // how its report begins
}

type ChatSkillAsk struct {
	Conn string `json:"conn"`
	URI  string `json:"uri"`
	Mark string `json:"mark,omitempty"` // of what the owner saw, to add it
}

type ChatSkillSeen struct {
	Name  string   `json:"name"`
	Text  string   `json:"text"`
	Files []string `json:"files,omitempty"`
	Size  int64    `json:"size"`
	Mark  string   `json:"mark"`
	ID    string   `json:"id,omitempty"` // once it is added
}

type ChatConnItem struct {
	URI   string `json:"uri"`
	Name  string `json:"name"`
	About string `json:"about,omitempty"`
	Size  int64  `json:"size,omitempty"`
}

type ChatConnTool struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	About string `json:"about,omitempty"`
	Reads bool   `json:"reads,omitempty"`
	Rule  string `json:"rule"` // allow, ask or never
}

type ChatConnPromptInfo struct {
	Name  string        `json:"name"`
	Title string        `json:"title"`
	About string        `json:"about,omitempty"`
	Args  []cards.Field `json:"args,omitempty"`
}

type ChatStoredIn struct {
	Q     string `json:"q,omitempty"`
	After string `json:"after,omitempty"`
}

type ChatStoredList struct {
	Items []ChatStoredFile `json:"items"`
	More  bool             `json:"more,omitempty"`
	Files int              `json:"files"` // altogether
	Bytes int64            `json:"bytes"`
	DB    int64            `json:"db"` // the size of the database
}

type ChatStoredFile struct {
	ChatFile
	At   int64         `json:"at"`
	Uses []ChatFileUse `json:"uses,omitempty"`
}

// ChatFileUse is where a file is used. Kind is chat, project, skill or
// canvas.
type ChatFileUse struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ChatSourceIn struct {
	Project string `json:"project"`
	Name    string `json:"name"`
	Text    string `json:"text"`
	URL     string `json:"url,omitempty"`   // of a page to read, instead of Text
	Repo    bool   `json:"repo,omitempty"`  // URL is a Git repository's; without a project it is only kept
	Again   string `json:"again,omitempty"` // a file to read anew from where it came
}

type ChatPlaceIn struct {
	File string `json:"file"`
	Page int    `json:"page,omitempty"`
	Said string `json:"said"`
}

type ChatPlaced struct {
	Page int    `json:"page,omitempty"`
	Text string `json:"text,omitempty"`
}

type ChatLinked struct {
	Site  string `json:"site"`
	Title string `json:"title"`
	Text  string `json:"text,omitempty"`
}

// ChatTyped is a message being typed, in a conversation or ("") a new one.
type ChatTyped struct {
	Conv string `json:"conv"`
	Text string `json:"text"`
}
