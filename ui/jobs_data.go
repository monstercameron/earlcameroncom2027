package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

func loadJobsData(ctx context.Context, _ *router.Context) (JobDataSummaryOut, error) {
	return JobsDataSummary.Call(ctx, struct{}{})
}

const jobsMCPAddress = "https://earlcameron.com/jobs/mcp"

// jobsMCPConfig is what an MCP client is given. The token is a placeholder.
const jobsMCPConfig = `{
  "mcpServers": {
    "jobs": {
      "type": "http",
      "url": "` + jobsMCPAddress + `",
      "headers": {
        "Authorization": "Bearer YOUR_TOKEN"
      }
    }
  }
}`

const jobsMCPCommand = `claude mcp add --transport http jobs ` + jobsMCPAddress + ` --header "Authorization: Bearer YOUR_TOKEN"`

func jobsBytes(n int64) string {
	if n < 1<<20 {
		return strconv.FormatInt(n>>10, 10) + " KB"
	}
	return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
}

func JobsDataPage(ctx context.Context, _ *router.Context, data rx.Read[JobDataSummaryOut]) h.Node {
	summary := rx.NewEqual(data.Peek(), func(a, b JobDataSummaryOut) bool { return false })
	audit := jobsRows(data.Peek().MCPAudit)
	rev, sampling, sending, hasFile := rx.New(0), rx.New(false), rx.New(false), rx.New(false)
	importOK, importMsg := rx.New(false), rx.New("")
	toaster := widgets.NewToaster(ctx, widgets.ToasterOpts{Position: widgets.ToastBottomEnd})

	refresh := func() {
		app.Go(ctx, func(ctx context.Context) {
			d, err := JobsDataSummary.Call(ctx, struct{}{})
			if err != nil {
				jobsFailed(toaster, "The numbers could not be refreshed", err)
				return
			}
			summary.Set(d)
			audit.Set(d.MCPAudit)
			rev.Update(func(n int) int { return n + 1 })
		})
	}
	send := func() {
		if sending.Peek() {
			return
		}
		sending.Set(true)
		importMsg.Set("")
		jobsUploadFromInput("jobs-import-file", "/jobs/import", func(body string, ok bool, errMsg string) {
			sending.Set(false)
			var out struct {
				OK      bool   `json:"ok"`
				Message string `json:"message"`
				Error   string `json:"error"`
			}
			_ = json.Unmarshal([]byte(body), &out)
			importOK.Set(ok && out.OK)
			if !ok || !out.OK {
				importMsg.Set(firstNonEmptyUI(out.Error, errMsg, "The file could not be read."))
				return
			}
			importMsg.Set(firstNonEmptyUI(out.Message, "The file is in."))
			refresh()
		})
	}

	return workspaceShell(ctx, wsPage{Key: "jobs", Title: "Jobs data", Crumb: "Data & MCP"}, func(ctx context.Context) h.Node {
		return h.Section(jobsPageWrap.Sheet(), h.Aria("labelledby", "jobs-data-title"),
			toaster.Node(ctx),
			jobsSubnavBar(ctx, "data"),
			h.H1(jobsTitle.Sheet(), h.ID("jobs-data-title"), h.T("Data and MCP")),
			h.Key(rev.Get, func(ctx context.Context, _ int) h.Node {
				d := summary.Peek()
				figures := h.Div(jobsKPIStrip.Sheet(),
					jobsFigure("Jobs", strconv.Itoa(d.Jobs), fmt.Sprintf("at %s, with %s", jobsCount(d.Companies, "company", "companies"), jobsCount(d.Requirements, "skill noted", "skills noted"))),
					jobsFigure("Applications", strconv.Itoa(d.Applications), jobsCount(d.Submissions, "sent form kept", "sent forms kept")),
					jobsFigure("Documents", strconv.Itoa(d.Documents), jobsCount(d.Communications, "message", "messages")+", "+jobsCount(d.Interviews, "interview", "interviews")),
					jobsFigure("Size of the database", jobsBytes(d.DBBytes), "SQLite, in one file"),
				)
				if d.Jobs > 0 {
					return figures
				}
				return h.Div(jobsDetailMain.Sheet(), figures, jobsPanelOf("Nothing here yet",
					h.P(jobsNote.Sheet(), h.T("Import a database below, or fill this one with made-up jobs to try things out.")),
					h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Add sample jobs"), Leading: cue("plus"), Variant: kit.Secondary, Busy: sampling.Get, Common: kit.Common{Size: kit.SizeSm}, OnClick: func() {
						sampling.Set(true)
						app.Go(ctx, func(ctx context.Context) {
							n, err := JobsLoadSample.Call(ctx, struct{}{})
							sampling.Set(false)
							if err != nil {
								jobsFailed(toaster, "No samples were added", err)
								return
							}
							toaster.Show(widgets.Toast{Title: kit.Lit(jobsCount(n, "sample job", "sample jobs") + " added"), Tone: widgets.ToneSuccess})
							refresh()
						})
					}})),
				))
			}),

			h.Div(jobsSplit2.Sheet(),
				jobsPanelOf("Take a copy with you",
					h.P(jobsProse.Sheet(), h.T("One SQLite file with every job, message, résumé and answer. Passwords and access tokens are left out.")),
					h.Div(kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Download the database"), Href: "/jobs/export", Leading: cue("download"),
						// Without it the router takes the link for a page of the app.
						Common: kit.Common{Attrs: []h.Item{h.Attr("download", "")}}})),
				),
				jobsPanelOf("Bring data in",
					h.P(jobsProse.Sheet(), h.T("A .sqlite3 file replaces everything here, after it has been checked. A .zip of résumés is added to what is here. Download a copy first.")),
					h.Label(jobsNote.Sheet(), h.Attr("for", "jobs-import-file"), h.T("Database or archive")),
					h.Div(jobsInlineRow.Sheet(),
						h.Input(jobsUploadInput.Sheet(), h.ID("jobs-import-file"), h.Data("jobs-file", "true"), h.Type("file"), h.Attr("accept", ".sqlite3,.sqlite,.db,.zip"),
							h.OnChange(func(e h.Event) { hasFile.Set(strings.TrimSpace(e.Value()) != "") })),
						kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Import"), ConfirmLabel: kit.Lit("Import this file?"), Leading: cue("upload"), Variant: kit.Secondary, Busy: sending.Get, BusyLabel: kit.Lit("Checking the file…"), Common: kit.Common{Disabled: func(t *rx.Track) bool { return !hasFile.Get(t) }}, OnClick: send}),
					),
					h.Key(func(t *rx.Track) string { return importMsg.Get(t) }, func(ctx context.Context, msg string) h.Node {
						if msg == "" {
							return h.None()
						}
						tone := widgets.ToneDanger
						if importOK.Peek() {
							tone = widgets.ToneSuccess
						}
						return widgets.Alert(ctx, widgets.AlertOpts{Tone: tone, Text: kit.Lit(msg), Live: true})
					}),
				),
			),

			h.Section(jobsPanel.Sheet(),
				h.H2(jobsPanelTitle.Sheet(), h.T("Connect an assistant")),
				h.P(jobsProse.Sheet(), h.T("An assistant that speaks MCP, such as Claude or ChatGPT, can search the jobs, keep the timeline and save tailored résumés. Every call it makes is listed below.")),
				h.Ol(jobsQuestions.Sheet(),
					h.Li(h.T("Create a token with the scope "), h.Code(wsMono.Sheet(), h.T("jobs:mcp")), h.T(" under "), kit.Link(ctx, kit.LinkOpts{Label: kit.Lit("Security"), Href: "/admin/security"}), h.T(". It is shown once.")),
					h.Li(h.T("Add this to the assistant's settings, with your token in place of "), h.Code(wsMono.Sheet(), h.T("YOUR_TOKEN")), h.T(".")),
				),
				widgets.CodeBlock(ctx, widgets.CodeBlockOpts{Code: jobsMCPConfig, Language: "json", Label: kit.Lit("MCP settings"), Wrap: true}),
				h.P(jobsNote.Sheet(), h.T("In Claude Code, this command does the same:")),
				widgets.CopyField(ctx, widgets.CopyFieldOpts{Value: jobsMCPCommand, Label: kit.Lit("Command for Claude Code"), NoSigil: true}),
				h.P(jobsNote.Sheet(), h.T("Some assistants only ask for the address:")),
				widgets.CopyField(ctx, widgets.CopyFieldOpts{Value: jobsMCPAddress, Label: kit.Lit("MCP address"), NoSigil: true}),
			),

			h.Section(jobsPanel.Sheet(),
				h.Div(jobsBetweenRow.Sheet(),
					h.H2(jobsPanelTitle.Sheet(), h.T("What assistants did")),
					kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Refresh"), Leading: cue("refresh"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm}, OnClick: refresh}),
				),
				// An empty stacked table has a row without cells, which a screen reader
				// cannot make sense of.
				h.Key(func(t *rx.Track) int { return jobsPages(len(audit.Get(t)), 20) + min(len(audit.Get(t)), 1) }, func(ctx context.Context, _ int) h.Node {
					if len(audit.Peek()) == 0 {
						return h.P(jobsNote.Sheet(), h.T("No assistant has called yet."))
					}
					return widgets.Table(ctx, widgets.TableOpts[MCPAuditOut]{
						Common: kit.Common{AriaLabel: kit.Lit("Calls over MCP")}, Rows: audit, Key: func(r MCPAuditOut) string { return strconv.FormatInt(r.ID, 10) },
						Dense: true, Ruled: true, Stack: true, PageSize: jobsPages(len(audit.Peek()), 20),
						Columns: []widgets.Column[MCPAuditOut]{
							{ID: "at", Title: kit.Lit("When (UTC)"), NoWrap: true, Value: func(r MCPAuditOut) string { return jobsDay(r.At) }},
							{ID: "tool", Title: kit.Lit("Tool"), RowHeader: true, Look: widgets.LookCode, Value: func(r MCPAuditOut) string { return r.Tool }},
							{ID: "ok", Title: kit.Lit("Result"), NoWrap: true, Value: func(r MCPAuditOut) string { return strconv.FormatBool(r.OK) }, Cell: func(_ context.Context, r MCPAuditOut) h.Node {
								if r.OK {
									return jobsSignalNode("good", "Done")
								}
								return jobsSignalNode("poor", "Failed")
							}},
							{ID: "ms", Title: kit.Lit("Took"), Numeric: true, NoWrap: true, Value: func(r MCPAuditOut) string { return fmt.Sprintf("%d ms", r.DurationMs) }},
							{ID: "token", Title: kit.Lit("Token"), NoWrap: true, Look: widgets.LookCode, Value: func(r MCPAuditOut) string { return firstNonEmptyUI(r.TokenPrefix, "–") }},
							{ID: "summary", Title: kit.Lit("Details"), Value: func(r MCPAuditOut) string { return firstNonEmptyUI(r.Summary, "–") }},
						},
					})
				}),
			),
		)
	})
}
