package ui

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

func loadJobsProfile(ctx context.Context, _ *router.Context) (JobProfileOut, error) {
	return JobsProfileGet.Call(ctx, struct{}{})
}

// jobsProfile is the state of /jobs/profile: the facts every résumé is made of,
// and the base résumé.
type jobsProfile struct {
	ctx     context.Context
	data    *rx.Signal[JobProfileOut]
	rev     *rx.Signal[int]
	toaster *widgets.Toaster
	fields  map[string]*rx.Signal[string]
	stored  map[string]*rx.Signal[string] // what the server has
	editing *rx.Signal[int64]             // the entry that is open as a form
	resume  *jobsResume
	// What is typed into the form of an entry, by section and ID. Any other change
	// draws the list again, and opening another entry closes this one.
	drafts map[string]*jobsEntryDraft
}

type jobsEntryDraft struct {
	old                                         JobProfileEntryDTO
	title, org, place, url, bullets, start, end *rx.Signal[string]
	on                                          *rx.Signal[bool]
}

func newJobsEntryDraft(e JobProfileEntryDTO) *jobsEntryDraft {
	return &jobsEntryDraft{e, rx.New(e.Title), rx.New(e.Org), rx.New(e.Place), rx.New(e.URL), rx.New(e.Bullets), rx.New(e.Start), rx.New(e.End), rx.New(e.OnResume)}
}

// entry is what the form holds now.
func (d *jobsEntryDraft) entry(t *rx.Track) JobProfileEntryDTO {
	e := d.old
	e.Title, e.Org, e.Place, e.URL, e.Bullets = d.title.Get(t), d.org.Get(t), d.place.Get(t), d.url.Get(t), d.bullets.Get(t)
	e.Start, e.End, e.OnResume = d.start.Get(t), d.end.Get(t), d.on.Get(t)
	return e
}

func (d *jobsEntryDraft) dirty(t *rx.Track) bool { return d != nil && d.entry(t) != d.old }

func jobsDraftKey(section string, id int64) string { return section + "/" + strconv.FormatInt(id, 10) }

func (p *jobsProfile) unsaved(t *rx.Track) bool {
	for k, s := range p.fields {
		if s.Get(t) != p.stored[k].Get(t) {
			return true
		}
	}
	for _, d := range p.drafts {
		if d.dirty(t) {
			return true
		}
	}
	// A profile without a base résumé starts with one written from the facts.
	return p.resume.dirty(t) && p.resume.text.Get(t) != p.data.Get(t).GeneratedText
}

func (p *jobsProfile) take(d JobProfileOut) {
	// Until there is a base résumé, the editor shows one written from the facts.
	// It follows them, or leaving the page would warn of words nobody typed.
	if old := p.data.Peek().GeneratedText; p.resume != nil && p.resume.saved.Peek() == "" && p.resume.text.Peek() == old && old != d.GeneratedText {
		p.resume.put(d.GeneratedText)
	}
	for _, group := range [][]JobProfileFieldDTO{d.Basics, d.Summary, d.Search, d.Accuracy} {
		for _, f := range group {
			if s := p.fields[f.Key]; s == nil {
				p.fields[f.Key], p.stored[f.Key] = rx.New(f.Value), rx.New(f.Value)
			} else {
				if s.Peek() == p.stored[f.Key].Peek() { // keep what is being typed
					s.Set(f.Value)
				}
				p.stored[f.Key].Set(f.Value)
			}
		}
	}
	p.data.Set(d)
	p.rev.Update(func(n int) int { return n + 1 })
}

// save runs one change and reads the profile again. again takes it back.
func (p *jobsProfile) save(busy *rx.Signal[bool], done, failed string, do, again func(context.Context) error) {
	if busy != nil {
		if busy.Peek() {
			return
		}
		busy.Set(true)
	}
	app.Go(p.ctx, func(ctx context.Context) {
		err := do(ctx)
		if busy != nil {
			busy.Set(false)
		}
		if err != nil {
			jobsFailed(p.toaster, failed, err)
			return
		}
		if done != "" {
			note := widgets.Toast{Title: kit.Lit(done), Tone: widgets.ToneSuccess}
			if again != nil {
				note.ActionLabel = kit.Lit("Undo")
				note.OnAction = func() { p.save(nil, "Put back", "It could not be put back", again, nil) }
			}
			p.toaster.Show(note)
		}
		d, err := JobsProfileGet.Call(ctx, struct{}{})
		if err != nil {
			jobsFailed(p.toaster, "The profile could not be read again", err)
			return
		}
		p.take(d)
	})
}

// group is one set of single facts, saved together.
func (p *jobsProfile) group(ctx context.Context, fields []JobProfileFieldDTO) h.Node {
	busy := rx.New(false)
	kinds := map[string]kit.TextKind{"email": kit.KindEmail, "tel": kit.KindTel, "url": kit.KindURL}
	grid, long := []h.Item{jobsFieldGrid.Sheet()}, []h.Item{}
	for _, f := range fields {
		o := kit.TextFieldOpts{Label: kit.Lit(f.Label), Value: p.fields[f.Key], Common: kit.Common{Description: kit.Lit(f.Hint)}}
		if f.Long {
			o.Multiline, o.Rows, o.AutoGrow = true, 4, true
			long = append(long, kit.TextField(ctx, o))
			continue
		}
		if k, ok := kinds[f.Type]; ok {
			o.Kind = k
		}
		grid = append(grid, kit.TextField(ctx, o))
	}
	changed := func(t *rx.Track) bool {
		for _, f := range fields {
			if p.fields[f.Key].Get(t) != p.stored[f.Key].Get(t) {
				return true
			}
		}
		return false
	}
	items := []h.Item{jobsPart.Sheet()}
	if len(grid) > 1 {
		items = append(items, h.Div(grid...))
	}
	items = append(items, long...)
	return h.Div(append(items, h.Div(kit.Button(ctx, kit.ButtonOpts{
		Label: kit.Lit("Save changes"), Leading: cue("check"), Busy: busy.Get, BusyLabel: kit.Lit("Saving…"),
		Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool { return !changed(t) }},
		OnClick: func() {
			vals := map[string]string{}
			for _, f := range fields {
				vals[f.Key] = strings.TrimSpace(p.fields[f.Key].Peek())
				p.fields[f.Key].Set(vals[f.Key])
			}
			p.save(busy, "Profile saved", "The profile was not saved", func(ctx context.Context) error {
				_, err := JobsProfileSaveFields.Call(ctx, vals)
				if err == nil {
					// The server can store a text tidied up. What it has then replaces
					// this one, or the page would count as unsaved for good.
					for k, v := range vals {
						p.stored[k].Set(v)
					}
				}
				return err
			}, nil)
		},
	})))...)
}

// jobsEntryKind names the parts of one kind of entry in its own words.
type jobsEntryKind struct {
	section, noun, title, org, place, bullets, hint, empty string
	dates                                                  bool
	of                                                     func(JobProfileOut) []JobProfileEntryDTO
}

var jobsEntryKinds = []jobsEntryKind{
	{section: "experience", noun: "role", title: "Job title", org: "Company", place: "Team or place", bullets: "Results, one on each line", hint: "Start with what changed, then how: “Cut build times from 9 to 2 minutes with …”.", empty: "Add the jobs you have had, the latest first.", dates: true, of: func(p JobProfileOut) []JobProfileEntryDTO { return p.Experience }},
	{section: "skill", noun: "skill group", title: "Name of the group", bullets: "Skills, with commas between them", hint: "Languages, frameworks, tools. The résumé lists them as you write them.", empty: "Add your skills in groups, such as languages and tools.", of: func(p JobProfileOut) []JobProfileEntryDTO { return p.Skills }},
	{section: "project", noun: "project", title: "Name of the project", org: "Your part in it", bullets: "What it does and what came of it, one on each line", empty: "Add projects that show what a job title does not.", dates: true, of: func(p JobProfileOut) []JobProfileEntryDTO { return p.Projects }},
	{section: "education", noun: "course or degree", title: "Course or degree", org: "School", place: "Place", bullets: "Details, one on each line", empty: "Add degrees, courses and certificates.", dates: true, of: func(p JobProfileOut) []JobProfileEntryDTO { return p.Education }},
}

// form edits an entry, or makes a new one when it has no ID.
func (p *jobsProfile) form(ctx context.Context, k jobsEntryKind, e JobProfileEntryDTO, closed func()) h.Node {
	key := jobsDraftKey(k.section, e.ID)
	d := p.drafts[key]
	if d == nil {
		d = newJobsEntryDraft(e)
		p.drafts[key] = d
	}
	title, org, place, url, bullets, start, end, on, busy := d.title, d.org, d.place, d.url, d.bullets, d.start, d.end, d.on, rx.New(false)
	shut := func() {
		delete(p.drafts, key)
		closed()
	}
	grid := []h.Item{jobsFieldGrid.Sheet(), kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(k.title), Required: true, Value: title})}
	if k.org != "" {
		grid = append(grid, kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(k.org), Value: org}))
	}
	if k.place != "" {
		grid = append(grid, kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(k.place), Value: place}))
	}
	if k.dates {
		// Text, not a month picker: a year alone is a good answer too.
		grid = append(grid,
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("From"), Placeholder: kit.Lit("2022-01 or 2022"), InputMode: "numeric", Value: start}),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("To"), Placeholder: kit.Lit("Empty means until now"), InputMode: "numeric", Value: end}),
			kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Link"), Kind: kit.KindURL, Placeholder: kit.Lit("https://"), Value: url}),
		)
	}
	label := "Save " + k.noun
	if e.ID == 0 {
		label = "Add " + k.noun
	}
	save := func() {
		next := JobProfileEntryDTO{ID: e.ID, Section: k.section, Title: title.Peek(), Org: org.Peek(), Place: place.Peek(), Start: start.Peek(), End: end.Peek(), URL: url.Peek(), Bullets: bullets.Peek(), OnResume: on.Peek()}
		var undo func(context.Context) error
		if e.ID > 0 {
			undo = func(ctx context.Context) error { _, err := JobsProfileSaveEntry.Call(ctx, e); return err }
		}
		p.save(busy, "Profile saved", "The "+k.noun+" was not saved", func(ctx context.Context) error {
			_, err := JobsProfileSaveEntry.Call(ctx, next)
			if err == nil {
				shut()
			}
			return err
		}, undo)
	}
	return h.Form(jobsPart.Sheet(), h.FormSubmit(busy.Get, save),
		h.Div(grid...),
		kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit(k.bullets), Multiline: true, Rows: 4, AutoGrow: true, Value: bullets, Common: kit.Common{Description: kit.Lit(k.hint)}}),
		h.Div(jobsBetweenRow.Sheet(),
			kit.Checkbox(ctx, kit.CheckboxOpts{Label: kit.Lit("Put it on the résumé"), Checked: on}),
			h.Div(jobsInlineRow.Sheet(),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Cancel"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: shut}),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit(label), Leading: cue("check"), Type: kit.TypeSubmit, Busy: busy.Get, Common: kit.Common{Size: kit.SizeSm}}),
			),
		),
	)
}

func (p *jobsProfile) entry(ctx context.Context, k jobsEntryKind, e JobProfileEntryDTO, i, n int) h.Node {
	move := func(dir string) func() {
		return func() {
			p.save(nil, "", "It could not be moved", func(ctx context.Context) error {
				_, err := JobsProfileMoveEntry.Call(ctx, JobProfileMoveIn{ID: e.ID, Dir: dir})
				return err
			}, nil)
		}
	}
	show := func() {
		next := e
		next.OnResume = !e.OnResume
		p.save(nil, "", "It could not be changed", func(ctx context.Context) error { _, err := JobsProfileSaveEntry.Call(ctx, next); return err }, nil)
	}
	remove := func() {
		p.save(nil, "Deleted "+e.Title, "It could not be deleted", func(ctx context.Context) error {
			_, err := JobsProfileDeleteEntry.Call(ctx, e.ID)
			return err
		}, func(ctx context.Context) error { // it comes back at the end of its list
			old := e
			old.ID = 0
			id, err := JobsProfileSaveEntry.Call(ctx, old)
			for at := n - 1; err == nil && at > i; at-- {
				_, err = JobsProfileMoveEntry.Call(ctx, JobProfileMoveIn{ID: id, Dir: "up"})
			}
			return err
		})
	}
	var line []string
	if e.Org != "" {
		line = append(line, e.Org)
	}
	if e.Place != "" {
		line = append(line, e.Place)
	}
	if e.Start != "" || e.End != "" {
		line = append(line, strings.TrimPrefix(jobsMonth(e.Start)+" to "+firstNonEmptyUI(jobsMonth(e.End), "now"), " to "))
	}
	if !e.OnResume {
		line = append(line, "not on the résumé")
	}
	toggle := "Put on the résumé"
	if e.OnResume {
		toggle = "Leave off the résumé"
	}
	return h.IfElse(func(t *rx.Track) bool { return p.editing.Get(t) == e.ID }, func(ctx context.Context) h.Node {
		return p.form(ctx, k, e, func() { p.editing.Set(0) })
	}, func(ctx context.Context) h.Node {
		line := line
		if p.drafts[jobsDraftKey(k.section, e.ID)].dirty(rx.Untracked()) {
			line = append(slices.Clone(line), "changes not saved yet")
		}
		return h.Div(jobsEntry.Sheet(),
			h.Div(jobsPart.Sheet(),
				h.Div(h.H3(jobsSubTitle.Sheet(), h.T(e.Title)), h.WhenItem(len(line) > 0, h.P(jobsNote.Sheet(), h.T(strings.Join(line, ", "))))),
				jobsLines(e.Bullets),
			),
			h.Div(jobsEntryActs.Sheet(),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Edit"), Leading: cue("edit"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("Edit " + e.Title)}, OnClick: func() { p.editing.Set(e.ID) }}),
				widgets.Menu(ctx, widgets.MenuOpts{
					Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit("More for " + e.Title)}, Label: kit.Lit("More"), Variant: kit.Ghost,
					Items: []widgets.MenuEntry{
						{ID: "up", Label: kit.Lit("Move up"), Disabled: rx.Const(i == 0), OnSelect: move("up")},
						{ID: "down", Label: kit.Lit("Move down"), Disabled: rx.Const(i == n-1), OnSelect: move("down")},
						{ID: "show", Label: kit.Lit(toggle), OnSelect: show},
						{ID: "line", Separator: true},
						{ID: "delete", Label: kit.Lit("Delete"), Leading: cue("trash"), Tone: widgets.ToneDanger, OnSelect: remove},
					},
				}),
			),
		)
	})
}

func (p *jobsProfile) entries(ctx context.Context, k jobsEntryKind) h.Node {
	adding := rx.New(false)
	return h.Div(jobsPart.Sheet(),
		h.Key(p.rev.Get, func(ctx context.Context, _ int) h.Node {
			list := k.of(p.data.Peek())
			if len(list) == 0 {
				return h.P(jobsNote.Sheet(), h.T(k.empty))
			}
			rows := []h.Item{jobsRecords.Sheet()}
			for i, e := range list {
				rows = append(rows, h.Li(jobsEntryRow.Sheet(), h.Data("jobs-record", "true"), p.entry(ctx, k, e, i, len(list))))
			}
			return h.Ul(rows...)
		}),
		h.IfElse(adding.Get, func(ctx context.Context) h.Node {
			return h.Div(jobsPart.Sheet(), jobsRule.Sheet(), h.H3(jobsSubTitle.Sheet(), h.T("New "+k.noun)), p.form(ctx, k, JobProfileEntryDTO{OnResume: true}, func() { adding.Set(false) }))
		}, func(ctx context.Context) h.Node {
			return h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Add " + k.noun), Leading: cue("plus"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() { adding.Set(true) }}))
		}),
	)
}

func (p *jobsProfile) facts(ctx context.Context) h.Node {
	d := p.data.Peek()
	single := func(id, title string, fields []JobProfileFieldDTO) widgets.Section {
		return widgets.Section{ID: "jobs-" + id, Title: kit.Lit(title), Body: func(ctx context.Context) h.Node { return p.group(ctx, fields) }}
	}
	many := func(title string, k jobsEntryKind) widgets.Section {
		return widgets.Section{ID: "jobs-" + k.section, Title: kit.Lit(title), Badge: kit.Fn(func(t *rx.Track) string { return strconv.Itoa(len(k.of(p.data.Get(t)))) }), Body: func(ctx context.Context) h.Node { return p.entries(ctx, k) }}
	}
	return widgets.Accordion(ctx, widgets.AccordionOpts{Multiple: true, Open: []int{2}, HeadingLevel: 2, Sections: []widgets.Section{
		single("contact", "Contact and links", d.Basics),
		single("summary", "Summary", d.Summary),
		many("Experience", jobsEntryKinds[0]),
		many("Skills", jobsEntryKinds[1]),
		many("Projects", jobsEntryKinds[2]),
		many("Education and training", jobsEntryKinds[3]),
		single("search", "What you are looking for", d.Search),
		single("accuracy", "Claims to keep accurate", d.Accuracy),
	}})
}

const jobsResumeFileID = "jobs-base-resume-file"

func (p *jobsProfile) base(ctx context.Context) h.Node {
	r := p.resume
	busy, sending, failed := rx.New(false), rx.New(false), rx.New("")
	store := func(text string) func(context.Context) error {
		return func(ctx context.Context) error {
			check, err := JobsSetBaseResume.Call(ctx, text)
			if err == nil {
				r.text.Set(text)
				r.saved.Set(text)
				r.check.Set(&check)
			}
			return err
		}
	}
	upload := func() {
		if sending.Peek() {
			return
		}
		sending.Set(true)
		failed.Set("")
		before := r.saved.Peek()
		jobsUploadFromInput(jobsResumeFileID, "/jobs/upload-base-resume", func(body string, ok bool, errMsg string) {
			sending.Set(false)
			var out struct {
				Text  string `json:"text"`
				Error string `json:"error"`
			}
			_ = json.Unmarshal([]byte(body), &out)
			if !ok || out.Text == "" {
				failed.Set(firstNonEmptyUI(out.Error, errMsg, "No text was found in the file."))
				return
			}
			r.saved.Set(out.Text)
			r.put(out.Text)
			note := widgets.Toast{Title: kit.Lit("Base résumé replaced"), Tone: widgets.ToneSuccess}
			if before != "" {
				note.ActionLabel = kit.Lit("Undo")
				note.OnAction = func() { p.save(nil, "Put back", "It could not be put back", store(before), nil) }
			}
			p.toaster.Show(note)
		})
	}
	return h.Div(jobsDetailMain.Sheet(),
		h.Section(jobsPanel.Sheet(),
			h.Div(jobsBetweenRow.Sheet(),
				h.Div(h.H2(jobsPanelTitle.Sheet(), h.T("Base résumé")), h.P(jobsNote.Sheet(), h.T("Every tailored résumé starts as a copy of this one."))),
				h.Div(jobsInlineRow.Sheet(),
					jobsResumeFiles(ctx, "/jobs/resume/base"),
					jobsCopy(ctx, p.toaster, "base résumé", r.text),
					// A draft in the editor: the saved résumé stays until it is saved.
					kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Write from profile"), Leading: cue("refresh"), Variant: kit.Secondary, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
						before := r.text.Peek()
						r.put(p.data.Peek().GeneratedText)
						p.toaster.Show(widgets.Toast{Title: kit.Lit("Written from the profile"), Text: kit.Lit("Read it through, then save it."), Tone: widgets.ToneInfo, ActionLabel: kit.Lit("Undo"), OnAction: func() { r.put(before) }})
					}}),
					kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save résumé"), Leading: cue("check"), Busy: busy.Get, BusyLabel: kit.Lit("Saving…"), Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool { return !r.dirty(t) }}, OnClick: func() {
						p.save(busy, "Base résumé saved", "The résumé was not saved", store(r.text.Peek()), nil)
					}}),
				),
			),
			r.node(ctx, "Base résumé text"),
		),
		jobsPanelOf("Use a file instead",
			h.Label(jobsNote.Sheet(), h.Attr("for", jobsResumeFileID), h.T("A PDF, Word or text file. Its text replaces the base résumé.")),
			h.Div(jobsInlineRow.Sheet(),
				h.Input(jobsUploadInput.Sheet(), h.ID(jobsResumeFileID), h.Data("jobs-file", "true"), h.Type("file"), h.Attr("accept", ".pdf,.docx,.txt,.md")),
				kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Upload"), Leading: cue("upload"), Variant: kit.Secondary, Busy: sending.Get, BusyLabel: kit.Lit("Reading the file…"), OnClick: upload}),
			),
			problem(failed),
		),
	)
}

func JobsProfilePage(ctx context.Context, rc *router.Context, data rx.Read[JobProfileOut]) h.Node {
	d := data.Peek()
	p := &jobsProfile{
		ctx: ctx, data: rx.NewEqual(d, func(a, b JobProfileOut) bool { return false }), rev: rx.New(0), editing: rx.New(int64(0)),
		toaster: widgets.NewToaster(ctx, widgets.ToasterOpts{Position: widgets.ToastBottomEnd}), fields: map[string]*rx.Signal[string]{}, stored: map[string]*rx.Signal[string]{}, drafts: map[string]*jobsEntryDraft{},
	}
	p.take(d)
	check := d.BaseCheck
	p.resume = newJobsResume(ctx, p.toaster, 0, firstNonEmptyUI(d.BaseResume, d.GeneratedText), &check)
	if strings.TrimSpace(d.BaseResume) == "" {
		p.resume.saved.Set("")
	}
	jobsLeaveGuard(ctx, rc, p.unsaved)
	tab := rx.New("facts")
	if rc != nil && rc.PeekQuery("tab") == "resume" {
		tab.Set("resume")
	}
	return workspaceShell(ctx, wsPage{Key: "jobs", Title: "Profile and résumé", Crumb: "Profile & résumé"}, func(ctx context.Context) h.Node {
		p.ctx = ctx
		return h.Section(jobsPageWrap.Sheet(), h.Aria("labelledby", "jobs-profile-title"),
			p.toaster.Node(ctx),
			jobsSubnavBar(ctx, "profile"),
			h.H1(jobsTitle.Sheet(), h.ID("jobs-profile-title"), h.T("Profile and résumé")),
			widgets.Tabs(ctx, widgets.TabsOpts{
				Label: kit.Lit("Profile and résumé"), Value: tab, Variant: widgets.TabLine, KeepMounted: true,
				OnChange: func(v string) {
					if rc != nil {
						rc.SetQueries(map[string]string{"tab": strings.TrimPrefix(v, "facts")}, router.WithReplace())
					}
				},
				Tabs: []widgets.Tab{
					{ID: "facts", Label: kit.Lit("Your facts"), Leading: cue("info"), Body: p.facts},
					{ID: "resume", Label: kit.Lit("Base résumé"), Leading: cue("file"), Body: p.base},
				},
			}),
		)
	})
}
