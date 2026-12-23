package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Speech beyond a spoken message: notes from a meeting, a recording written
// down, two people interpreted, and languages. listen and speak use Glimmer's
// own hearing and voice (chat_speech.go), or the browser's.

// hearing is what listen is to do.
type hearing struct {
	Who   string               // listening anew for the same one doesn't end the last time first
	Lang  string               // such as es-ES; "" is the browser's
	Sound any                  // where the sound comes from, if not the microphone
	Quiet time.Duration        // how long nothing may be heard before it ends; 0 is for ever
	Heard func(all string)     // everything so far, still changing at its end
	Said  func(phrase string)  // one phrase that won't change any more
	Done  func(problem string) // it has ended
}

// ---- Languages ----------------------------------------------------------------------------------

var spokenLangs = [][2]string{
	{"en-US", "English (US)"}, {"en-GB", "English (UK)"}, {"es-ES", "Spanish (Spain)"}, {"es-MX", "Spanish (Mexico)"},
	{"fr-FR", "French"}, {"de-DE", "German"}, {"it-IT", "Italian"}, {"pt-BR", "Portuguese (Brazil)"}, {"pt-PT", "Portuguese (Portugal)"},
	{"nl-NL", "Dutch"}, {"pl-PL", "Polish"}, {"sv-SE", "Swedish"}, {"ro-RO", "Romanian"}, {"tr-TR", "Turkish"},
	{"ru-RU", "Russian"}, {"uk-UA", "Ukrainian"}, {"el-GR", "Greek"}, {"ar-SA", "Arabic"}, {"he-IL", "Hebrew"},
	{"hi-IN", "Hindi"}, {"zh-CN", "Chinese (Mandarin)"}, {"ja-JP", "Japanese"}, {"ko-KR", "Korean"}, {"vi-VN", "Vietnamese"}, {"id-ID", "Indonesian"},
}

var speechLangs = func() (out []kit.Option) {
	for _, l := range spokenLangs {
		out = append(out, kit.Option{Value: l[0], Label: kit.Lit(l[1])})
	}
	return out
}()

func langName(code string) string {
	for _, l := range spokenLangs {
		if l[0] == code || strings.HasPrefix(l[0], code+"-") {
			name, _, _ := strings.Cut(l[1], " (")
			return name
		}
	}
	return code
}

// The commonest short words tell languages in Latin letters apart.
var smallWords = map[string]string{
	"en": "the and is of to in that it you for with this are was have not be on as your",
	"es": "el la los las de que y en un una es por con para no se lo como más pero su del está",
	"fr": "le la les de des et est un une que dans pour pas vous nous sur avec il elle ce du au qui sont",
	"de": "der die das und ist nicht ein eine zu den mit sie von auf für im dem ich es sich auch wird",
	"it": "il la di che e un una per non sono con del della è le i gli si come anche questo più",
	"pt": "o a os as de que e um uma para não com do da em é por mais se como você está são no na",
	"nl": "de het een en van is dat niet in op te met voor zijn je ik aan er ook maar",
	"pl": "i w nie na się z do to że jest jak o co po ale dla od tak czy",
	"sv": "och att det är en som på för av med den till inte har de ett om jag kan",
	"tr": "bir ve bu için ile da de çok ne gibi ama daha değil var olarak",
}

// tongue is the language a text is in, as two letters, or "" when it is too
// short to tell.
func tongue(s string) string {
	marks, letters, latin := map[string]int{}, 0, 0
	for _, r := range s {
		if !unicode.IsLetter(r) {
			continue
		}
		letters++
		switch {
		case r < 0x250:
			latin++
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			marks["ja"] += 3
		case unicode.Is(unicode.Han, r):
			marks["zh"]++
		case unicode.Is(unicode.Hangul, r):
			marks["ko"]++
		case strings.ContainsRune("іїєґІЇЄҐ", r):
			marks["uk"] += 30
		case unicode.Is(unicode.Cyrillic, r):
			marks["ru"]++
		case unicode.Is(unicode.Greek, r):
			marks["el"]++
		case unicode.Is(unicode.Arabic, r):
			marks["ar"]++
		case unicode.Is(unicode.Hebrew, r):
			marks["he"]++
		case unicode.Is(unicode.Devanagari, r):
			marks["hi"]++
		}
	}
	if letters == 0 {
		return ""
	}
	if latin*2 < letters {
		best := ""
		for k, n := range marks {
			if best == "" || n > marks[best] || n == marks[best] && k < best {
				best = k
			}
		}
		return best
	}
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
	best, most, second := "", 0, 0
	for _, k := range []string{"en", "es", "fr", "de", "it", "pt", "nl", "pl", "sv", "tr"} {
		n, own := 0, strings.Fields(smallWords[k])
		for _, w := range words {
			if slices.Contains(own, w) {
				n++
			}
		}
		if n > most {
			best, most, second = k, n, most
		} else if n > second {
			second = n
		}
	}
	if most < 2 || most == second || most*12 < len(words) {
		return ""
	}
	return best
}

// ---- Its own voice, heard back ----------------------------------------------------------------------

// overheard is what someone says while Glimmer is speaking. The microphone
// hears the loudspeaker too, so words that are being read out don't count;
// it takes two others, or one that means stop.
func overheard(heard, reading string) string {
	bare := func(w string) string {
		return strings.ToLower(strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }))
	}
	own := map[string]bool{}
	for _, w := range strings.Fields(reading) {
		own[bare(w)] = true
	}
	words, from, run := strings.Fields(heard), -1, 0
	halts := []string{"stop", "wait", "no", "okay", "ok", "hey", "glimmer", "pause", "quiet", "para", "espera", "alto", "arrête", "halt"}
	if len(words) > 0 { // the last may be half of one
		last := bare(words[len(words)-1])
		for w := range own {
			if strings.HasPrefix(w, last) && !slices.Contains(halts, last) {
				own[last] = true
				break
			}
		}
	}
	for i, w := range words {
		if own[bare(w)] {
			if run++; run > 2 {
				from = -1 // the loudspeaker again
			}
		} else if run = 0; from < 0 {
			from = i
		}
	}
	if from < 0 {
		return ""
	}
	n, halt := 0, false
	for _, w := range words[from:] {
		if b := bare(w); !own[b] {
			n++
			halt = halt || slices.Contains(halts, b)
		}
	}
	if n > 1 || halt {
		return strings.Join(words[from:], " ")
	}
	return ""
}

// ---- Notes from what is said --------------------------------------------------------------------------

const (
	notesKey = "ec-chat-notes"
	notesAsk = "Turn this recording into notes on a canvas: what it was about, what was decided, and what has to be done, by whom and by when. It was written down by a speech recogniser, so put right what it clearly misheard, and say where you aren't sure."
)

// notes writes down a meeting, a lecture or thoughts out loud.
type notes struct {
	on   *rx.Signal[bool]
	text *rx.Signal[string] // the finished phrases, one on each line with its time
	now  *rx.Signal[string] // the one being said
	from time.Time
	idle *rx.Signal[bool] // it is paused
	past time.Duration    // before the last pause
	turn int              // which stretch of listening this is; what an older one still hears is thrown away
	then func()           // once the last words are there
}

func newNotes() *notes {
	return &notes{on: rx.New(false), text: rx.New(""), now: rx.New(""), idle: rx.New(false)}
}

func lapse(s float64) string {
	n := int(s)
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

func (n *notes) spent() float64 {
	if n.idle.Peek() {
		return n.past.Seconds()
	}
	return (n.past + time.Since(n.from)).Seconds()
}

func (c *chatState) takeNotes() {
	n := c.notes
	if n.on.Peek() {
		return
	}
	n.text.Set(keptLocal(notesKey)) // a tab that closed left it
	n.past = 0
	n.on.Set(true)
	keepAwake(true)
	c.hearNotes()
}

func (c *chatState) hearNotes() {
	n := c.notes
	n.idle.Set(false)
	n.now.Set("")
	n.from = time.Now()
	n.turn++
	turn := n.turn
	listen(hearing{Lang: c.myLang(), Said: func(p string) {
		if n.turn != turn {
			return
		}
		n.text.Update(func(s string) string { return s + "[" + lapse(n.spent()) + "] " + p + "\n" })
		keepLocal(notesKey, n.text.Peek())
		n.now.Set("")
	}, Heard: func(all string) {
		if n.turn != turn {
			return
		}
		w := strings.Fields(all)
		n.now.Set(strings.Join(w[max(0, len(w)-24):], " "))
	}, Done: func(problem string) {
		if n.turn != turn || !n.on.Peek() {
			return
		}
		n.past += time.Since(n.from)
		n.idle.Set(true)
		n.now.Set("")
		if problem != "" {
			c.problem.Set(problem)
		}
		if then := n.then; then != nil {
			n.then = nil
			then()
		}
	}})
}

func (c *chatState) endNotes(use bool) {
	n := c.notes
	if use && !n.idle.Peek() { // the last words are still on their way
		if n.then == nil {
			n.then = func() { c.endNotes(true) }
			stopListening()
		}
		return
	}
	n.turn++
	n.then = nil
	n.on.Set(false)
	stopListening()
	keepAwake(false)
	text := strings.TrimSpace(n.text.Peek())
	if !use {
		keepLocal(notesKey, "")
		return
	}
	if text == "" {
		c.say("Nothing was said.")
		return
	}
	c.attachText("Recording "+time.Now().Format("2 January 15.04")+".txt", text, func(f ChatFile) {
		keepLocal(notesKey, "")
		if c.live.Peek() || strings.TrimSpace(c.draft.Peek()) != "" { // not over what is being written
			c.addFile(f)
			return
		}
		parent := ""
		if l := c.turns.Peek(); len(l) > 0 {
			parent = l[len(l)-1].ID
		}
		c.send(ChatSendIn{Parent: parent, Text: notesAsk, Files: []string{f.ID}}, nil)
	})
}

// attachText keeps a text as a file.
func (c *chatState) attachText(name, text string, fn func(ChatFile)) {
	c.upload.Update(func(n int) int { return n + 1 })
	app.Go(c.ctx, func(ctx context.Context) {
		v, err := ChatAttach.Call(ctx, rpc.MultipartFile{Field: "file", Filename: name, ContentType: "text/plain", Size: int64(len(text)), Body: strings.NewReader(text)}, nil, nil)
		c.upload.Update(func(n int) int { return n - 1 })
		if err != nil {
			c.fail(err)
			return
		}
		fn(v)
	})
}

func (c *chatState) notesPanel(ctx context.Context) h.Node {
	n := c.notes
	return h.Div(h.If(n.on.Get, func(ctx context.Context) h.Node {
		tick := seconds(ctx)
		return h.Section(chatVoice.Sheet(), h.Attr("aria-label", "Taking notes"), h.Attr("data-ec", "notes"),
			h.P(chatNaming.Sheet(), h.BindAttr("data-busy", func(t *rx.Track) string {
				if n.idle.Get(t) {
					return ""
				}
				return "yes"
			}), signature(ctx), h.Span(h.Attr("role", "status"), h.Text(func(t *rx.Track) string {
				if n.idle.Get(t) {
					return "Paused"
				}
				return "Writing down what is said"
			})), h.Span(meta.Sheet(), h.Text(func(t *rx.Track) string { tick.Get(t); n.idle.Get(t); return lapse(n.spent()) }))),
			h.P(chatVoiceText.Sheet(), h.Text(func(t *rx.Track) string {
				if s := n.now.Get(t); s != "" {
					return s
				}
				l := strings.Split(strings.TrimSpace(n.text.Get(t)), "\n")
				_, last, _ := strings.Cut(l[len(l)-1], "] ")
				return last
			})),
			h.Div(chatActs.Sheet(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Make notes"), OnClick: func() { c.endNotes(true) }, Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{ctaInk.Sheet()}}}),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
					if n.idle.Get(t) {
						return "Go on"
					}
					return "Pause"
				}), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
					if n.idle.Peek() {
						c.hearNotes()
					} else {
						stopListening()
					}
				}}),
				c.small(ctx, "Throw it away", func() { c.endNotes(false) })),
			h.P(meta.Sheet(), h.T("Only the words are kept, not the sound. Tell the others that you are taking notes.")))
	}))
}

// myLang is the language the owner speaks, as set in Settings.
func (c *chatState) myLang() string { return c.shelf.Peek().Prefs.Look["lang"] }

// ---- A recording -------------------------------------------------------------------------------------------

// recorded says whether a file is sound or film.
func recorded(f device.File) bool {
	if strings.HasPrefix(f.Type, "audio/") || strings.HasPrefix(f.Type, "video/") {
		return true
	}
	name := strings.ToLower(f.Name)
	return slices.ContainsFunc([]string{".mp3", ".m4a", ".wav", ".ogg", ".opus", ".flac", ".aac", ".mp4", ".webm", ".mov", ".mkv", ".m4v"}, func(e string) bool { return strings.HasSuffix(name, e) })
}

// filmStills is how many pictures are taken from a film.
const filmStills = 8

// openRecording offers what can be had from a sound or film file: Glimmer
// reads words and pictures only.
func (c *chatState) openRecording(f device.File) {
	c.pop.show(f.Name, func(ctx context.Context) h.Node {
		film, ready, busy := rx.New(false), rx.New(false), rx.New("")
		text, now, at, wrong := rx.New(""), rx.New(""), rx.New(0.0), rx.New("")
		var r *reel
		enough := func() {}
		rx.OnCleanup(ctx, func() {
			enough()
			if busy.Peek() == "words" {
				stopListening()
			}
			if r != nil {
				r.close()
			}
		})
		app.Go(ctx, func(ctx context.Context) {
			v, err := openReel(ctx, f)
			if err != nil {
				wrong.Set("Sorry, " + err.Error() + ".")
				return
			}
			r = v
			film.Set(v.film())
			ready.Set(true)
		})
		name := f.Name
		if i := strings.LastIndex(name, "."); i > 0 {
			name = name[:i]
		}
		finish := func() {
			s := strings.TrimSpace(text.Peek())
			busy.Set("")
			if s == "" {
				wrong.Set("No words were heard in it.")
				return
			}
			c.attachText(name+", written down.txt", s, func(v ChatFile) {
				c.addFile(v)
				c.pop.open.Set(false)
				c.say("Added to the message you're writing.")
			})
		}
		mine := ownHears(c.myLang())
		words := func() {
			busy.Set("words")
			wrong.Set("")
			text.Set("")
			if mine {
				part, cancel := context.WithCancel(ctx)
				enough = cancel
				app.Go(ctx, func(context.Context) {
					defer cancel()
					err := writeDown(part, f, at.Set, func(secs float64, p string) {
						text.Update(func(s string) string { return s + "[" + lapse(secs) + "] " + p + "\n" })
						now.Set(p)
					})
					if ctx.Err() != nil {
						return
					}
					if err != nil && part.Err() == nil {
						if wrong.Set(err.Error()); text.Peek() == "" {
							mine = false // the browser may manage
							busy.Set("")
							return
						}
					}
					finish()
				})
				return
			}
			app.Go(ctx, func(ctx context.Context) {
				sound, err := r.play(ctx)
				if err != nil {
					busy.Set("")
					wrong.Set("Sorry, " + err.Error() + ".")
					return
				}
				listen(hearing{Lang: c.myLang(), Sound: sound, Said: func(p string) {
					text.Update(func(s string) string { return s + "[" + lapse(r.at()) + "] " + p + "\n" })
				}, Heard: func(all string) {
					w := strings.Fields(all)
					now.Set(strings.Join(w[max(0, len(w)-24):], " "))
				}, Done: func(problem string) {
					if busy.Peek() != "words" {
						return
					}
					if problem != "" {
						wrong.Set(problem)
					}
					finish()
				}})
				for busy.Peek() == "words" && ctx.Err() == nil {
					time.Sleep(500 * time.Millisecond)
					if at.Set(r.at()); r.over() {
						time.Sleep(1500 * time.Millisecond) // the last words are still on their way
						stopListening()
						return
					}
				}
			})
		}
		stills := func() {
			busy.Set("stills")
			wrong.Set("")
			app.Go(ctx, func(ctx context.Context) {
				defer busy.Set("")
				for i := range filmStills {
					t := r.length() * (float64(i) + 0.5) / filmStills
					at.Set(t)
					mf, err := r.still(ctx, t)
					if err == nil {
						mf.Filename = name + " at " + strings.ReplaceAll(lapse(t), ":", ".") + ".jpg"
						var v ChatFile
						if v, err = ChatAttach.Call(ctx, mf, nil, nil); err == nil {
							c.addFile(v)
							continue
						}
					}
					wrong.Set("Sorry, that didn't work: " + messageOf(err))
					return
				}
				c.pop.open.Set(false)
				c.say("Added to the message you're writing.")
			})
		}
		return h.Div(chatForm.Sheet(), h.Attr("data-ec", "recording"),
			h.WhenItem(mine, h.P(h.T("Glimmer can write down what is said in it, if that is in English. The recording itself isn't kept."))),
			h.WhenItem(!mine, h.P(h.T("Glimmer can't listen to this, but this browser can write down what is said, for Glimmer to read. It has to play the file through, without a sound, so it takes as long as the recording."))),
			h.WhenItem(!mine && !canTranscribe(), h.P(chatWrong.Sheet(), h.T("This browser can't do that with a file. Chrome on a computer can, from version 135."))),
			h.P(chatWrong.Sheet(), h.Attr("role", "alert"), h.Text(wrong.Get)),
			h.Div(h.Key(func(t *rx.Track) string {
				if !ready.Get(t) {
					return "wait"
				}
				return "is " + busy.Get(t)
			}, func(ctx context.Context, s string) h.Node {
				switch s {
				case "wait":
					return h.P(meta.Sheet(), h.Text(func(t *rx.Track) string {
						if wrong.Get(t) != "" {
							return ""
						}
						return "Opening it…"
					}))
				case "is ":
					return h.Div(chatActs.Sheet(), chatLeft.Sheet(), h.WhenItem(mine || canTranscribe(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Write down what is said"), OnClick: words, Common: kit.Common{Attrs: []h.Item{ctaInk.Sheet()}}})),
						h.WhenItem(film.Peek(), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Take " + count(filmStills, "picture") + " from it"), Variant: kit.Secondary, OnClick: stills})),
						h.Span(meta.Sheet(), h.T(lapse(r.length()))))
				}
				acts := []h.Item{chatActs.Sheet(), chatLeft.Sheet(), h.Span(meta.Sheet(), h.Text(func(t *rx.Track) string { return lapse(at.Get(t)) + " of " + lapse(r.length()) }))}
				if s == "is words" {
					acts = append(acts, c.small(ctx, "Stop and use what there is", func() { enough(); stopListening() }))
				}
				return h.Div(chatForm.Sheet(), h.P(chatVoiceText.Sheet(), h.Text(now.Get)), h.Div(acts...))
			})))
	})
}

// ---- Interpreting -----------------------------------------------------------------------------------------------

type said struct {
	N         int
	Lang      string
	Text, Out string
}

// interpret puts what two people say into each other's language, aloud. It
// is asked beside the chat, so it is quick and leaves nothing behind unless
// it is kept.
func (c *chatState) interpret() {
	look := c.shelf.Peek().Prefs.Look
	mine := rx.New(orElse(look["lang"], "en-US"))
	theirs := rx.New(orElse(look["other"], "es-ES"))
	lines := rx.NewEqual([]said{}, never)
	side := rx.New("") // whose turn it is to be listened to: mine, theirs or nobody's
	c.popWide.show("Interpret between two people", func(ctx context.Context) h.Node {
		heard, busy, turns, n := rx.New(""), rx.New(false), rx.New(true), 0
		rx.OnCleanup(ctx, func() { side.Set(""); stopListening(); hush() })
		var hear func(who string)
		put := func(who, text string) {
			from, to, next := mine.Peek(), theirs.Peek(), "theirs"
			if who == "theirs" {
				from, to, next = to, from, "mine"
			}
			busy.Set(true)
			app.Go(ctx, func(ctx context.Context) {
				out, err := ChatInterpret.Call(ctx, ChatInterpretIn{Text: text, From: langName(from), To: langName(to)})
				busy.Set(false)
				if err != nil {
					c.fail(err)
					return
				}
				lines.Update(func(l []said) []said { return append(slices.Clone(l), said{len(l), from, text, out}) })
				speak(out, look["voice:"+short(to)], to, 1, true, func() {
					if turns.Peek() && ctx.Err() == nil && side.Peek() == "" {
						hear(next)
					}
				})
			})
		}
		hear = func(who string) {
			hush()
			heard.Set("")
			side.Set(who)
			lang := mine.Peek()
			if who == "theirs" {
				lang = theirs.Peek()
			}
			n++
			turn, timer, last := n, 0, ""
			listen(hearing{Who: "interpreter", Lang: lang, Quiet: time.Minute, Heard: func(all string) {
				if turn != n {
					return
				}
				heard.Set(all)
				last = all
				timer++
				at := timer
				rx.After(ctx, voicePause, func() {
					if at == timer && turn == n && side.Peek() == who {
						stopListening()
					}
				})
			}, Done: func(problem string) {
				if turn != n {
					return
				}
				side.Set("")
				if problem != "" {
					c.problem.Set(problem)
				} else if last != "" {
					put(who, last)
				}
			}})
		}
		press := func(who string, sig *rx.Signal[string]) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: kit.Fn(func(t *rx.Track) string {
				if side.Get(t) == who {
					return "Listening for " + langName(sig.Get(t)) + "…"
				}
				return "Speak " + langName(sig.Get(t))
			}), Variant: kit.Secondary, Pressed: func(t *rx.Track) bool { return side.Get(t) == who }, Common: kit.Common{Disabled: busy.Get}, OnClick: func() {
				if side.Peek() == who {
					stopListening()
					return
				}
				hear(who)
			}})
		}
		keep := func(key string) func(string) {
			return func(v string) { c.prefs(func(p *ChatPrefs) { p.Look[key] = v }, "") }
		}
		return h.Div(chatStack.Sheet(), h.Attr("data-ec", "interpret"), problem(c.problem),
			h.Div(chatGrid.Sheet(), kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("One speaks"), Value: mine, Options: speechLangs, OnChange: keep("lang")}),
				kit.Select(ctx, kit.SelectOpts{Label: kit.Lit("The other speaks"), Value: theirs, Options: speechLangs, OnChange: keep("other")})),
			h.Div(chatActs.Sheet(), chatLeft.Sheet(), press("mine", mine), press("theirs", theirs), kit.Switch(ctx, kit.SwitchOpts{Label: kit.Lit("Take turns by itself"), On: turns})),
			h.P(chatVoiceText.Sheet(), h.Attr("role", "status"), h.Text(func(t *rx.Track) string {
				if busy.Get(t) {
					return "Translating…"
				}
				return heard.Get(t)
			})),
			h.Ol(chatRows2.Sheet(), h.Attr("aria-label", "What was said"), h.ForSlice(func(t *rx.Track) []said {
				l := slices.Clone(lines.Get(t))
				slices.Reverse(l)
				return l
			}, func(s said) int { return s.N }, nil, func(ctx context.Context, item rx.Read[said], _ rx.Read[int]) h.Node {
				s := item.Peek()
				to := theirs.Peek()
				if s.Lang == to {
					to = mine.Peek()
				}
				return h.Li(chatFound.Sheet(), h.P(chatSay.Sheet(), h.Attr("lang", s.Lang), h.T(s.Text)), h.P(chatVoiceText.Sheet(), h.Attr("lang", to), h.T(s.Out)))
			})),
			h.Div(h.If(func(t *rx.Track) bool { return len(lines.Get(t)) > 0 }, func(ctx context.Context) h.Node {
				return h.Div(chatActs.Sheet(), chatLeft.Sheet(), c.small(ctx, "Add it to my message", func() {
					var b strings.Builder
					for _, s := range lines.Peek() {
						fmt.Fprintf(&b, "%s: %s\n(%s)\n\n", langName(s.Lang), s.Text, s.Out)
					}
					c.attachText("Interpreted "+time.Now().Format("2 January 15.04")+".txt", b.String(), func(f ChatFile) { c.addFile(f); c.popWide.open.Set(false) })
				}), c.small(ctx, "Start again", func() { lines.Set([]said{}) }))
			})))
	})
}

func short(lang string) string { s, _, _ := strings.Cut(lang, "-"); return s }

func orElse(s, other string) string {
	if s == "" {
		return other
	}
	return s
}
