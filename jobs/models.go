//go:build !js || !wasm

package jobs

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The 6 Jira-style Kanban columns covering every legacy review-app status
// while preserving the exact status string in SQLite.
const (
	StageLeads        = "leads"
	StagePreparing    = "preparing"
	StageApplied      = "applied"
	StageScreening    = "screening"
	StageInterviewing = "interviewing"
	StageClosed       = "closed"
)

// StageDef describes one Kanban column.
type StageDef struct {
	ID            string   `json:"id"`
	Label         string   `json:"label"`
	DefaultStatus string   `json:"defaultStatus"`
	Tone          string   `json:"tone"` // neutral, amber, emerald, rose
	Statuses      []string `json:"statuses"`
}

// Stages lists the 6 Kanban columns in pipeline order.
var Stages = []StageDef{
	{ID: StageLeads, Label: "Leads", DefaultStatus: "Research", Tone: "neutral", Statuses: []string{"Research", "Interested"}},
	{ID: StagePreparing, Label: "Preparing", DefaultStatus: "Preparing", Tone: "amber", Statuses: []string{"Preparing"}},
	{ID: StageApplied, Label: "Applied", DefaultStatus: "Applied", Tone: "emerald", Statuses: []string{"Applied"}},
	{ID: StageScreening, Label: "Screening", DefaultStatus: "Screening", Tone: "emerald", Statuses: []string{"Screening"}},
	{ID: StageInterviewing, Label: "Interviewing", DefaultStatus: "Interviewing", Tone: "emerald", Statuses: []string{"Interviewing"}},
	{ID: StageClosed, Label: "Offer / Closed", DefaultStatus: "Closed", Tone: "rose", Statuses: []string{"Offer", "Accepted", "Rejected", "Withdrawn", "Closed"}},
}

// AllStatuses are every exact application/job status stored in SQLite.
var AllStatuses = []string{
	"Research", "Interested", "Preparing", "Applied", "Screening", "Interviewing",
	"Offer", "Accepted", "Rejected", "Withdrawn", "Closed",
}

var statusOrder = AllStatuses

var statusStageKind = map[string]string{
	"Research": "open", "Interested": "open", "Preparing": "open",
	"Applied": "active", "Screening": "active", "Interviewing": "active",
	"Offer": "active", "Accepted": "closed", "Rejected": "closed",
	"Withdrawn": "closed", "Closed": "closed",
}

// StageOfStatus maps any exact SQLite status to one of the 6 Kanban columns.
func StageOfStatus(status string) string {
	switch strings.TrimSpace(status) {
	case "Preparing":
		return StagePreparing
	case "Applied":
		return StageApplied
	case "Screening":
		return StageScreening
	case "Interviewing":
		return StageInterviewing
	case "Offer", "Accepted", "Rejected", "Withdrawn", "Closed":
		return StageClosed
	default:
		return StageLeads
	}
}

// DefaultStatusForStage returns the canonical SQLite status when moving a card into stage,
// or "" for a name that is neither a stage nor a status.
func DefaultStatusForStage(stage string) string {
	for _, s := range Stages {
		if s.ID == stage {
			return s.DefaultStatus
		}
	}
	// Allow passing an exact SQLite status directly.
	if IsValidStatus(stage) {
		return stage
	}
	return ""
}

// IsValidStatus reports whether s is a supported SQLite job/application status.
func IsValidStatus(s string) bool {
	for _, x := range AllStatuses {
		if x == s {
			return true
		}
	}
	return false
}

func statusRank(s string) int {
	for i, x := range statusOrder {
		if x == s {
			return i
		}
	}
	return 0
}

const (
	rankApplied   = 3
	rankScreening = 4
	rankInterview = 5
	rankOffer     = 6
	rankAccepted  = 7
)

// ScorePart is one component of the 100-point rubric.
type ScorePart struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Got   int    `json:"got"`
	Max   int    `json:"max"`
	Pct   int    `json:"pct"`
}

var scoreFieldDefs = []struct {
	key, label string
	max        int
}{
	{"score_role", "Role direction", 30},
	{"score_qualifications", "Qualifications", 25},
	{"score_location", "Location", 20},
	{"score_pay", "Pay", 15},
	{"score_availability", "Still open", 10},
}

// Job is a rich summary row used on Kanban cards, List rows, and Triage.
type Job struct {
	ID                  int64       `json:"id"`
	Company             string      `json:"company"`
	Title               string      `json:"title"`
	Category            string      `json:"category,omitempty"`
	Industry            string      `json:"industry"`
	Location            string      `json:"location"`
	LocationEligibility string      `json:"locationEligibility,omitempty"`
	URL                 string      `json:"url"`
	Status              string      `json:"status"`    // effective status (app_status overrides jobs.status)
	RawStatus           string      `json:"rawStatus"` // jobs.status
	AppStatus           string      `json:"appStatus,omitempty"`
	Stage               string      `json:"stage"` // one of the 6 Kanban columns
	Priority            string      `json:"priority"`
	WorkArrangement     string      `json:"workArrangement"`
	WorkBadges          []string    `json:"workBadges,omitempty"`
	EmploymentType      string      `json:"employmentType,omitempty"`
	Seniority           string      `json:"seniority,omitempty"`
	SalaryMin           int         `json:"salaryMin,omitempty"`
	SalaryMax           int         `json:"salaryMax,omitempty"`
	Currency            string      `json:"currency,omitempty"`
	SalaryPeriod        string      `json:"salaryPeriod,omitempty"`
	SalaryDisplay       string      `json:"salaryDisplay"`
	PayAnnual           int         `json:"payAnnual,omitempty"` // lowest listed pay as a yearly figure, for sorting
	CompensationNotes   string      `json:"compensationNotes,omitempty"`
	HasScore            bool        `json:"hasScore"`
	Score               int         `json:"score"`
	ScoreParts          []ScorePart `json:"scoreParts,omitempty"`
	ScoreConfidence     string      `json:"scoreConfidence,omitempty"`
	ScoreExplanation    string      `json:"scoreExplanation,omitempty"`
	ScoreAsOf           string      `json:"scoreAsOf,omitempty"`
	ScoreVersion        string      `json:"scoreVersion,omitempty"`
	WeakPart            string      `json:"weakPart,omitempty"`
	DateFound           string      `json:"dateFound,omitempty"`
	PostingDate         string      `json:"postingDate,omitempty"`
	PostedAge           string      `json:"postedAge,omitempty"`
	AppliedDate         string      `json:"appliedDate,omitempty"`
	DaysSinceApplied    int         `json:"daysSinceApplied,omitempty"`
	FollowUpDate        string      `json:"followUpDate,omitempty"`
	FollowUpState       string      `json:"followUpState,omitempty"`  // overdue, soon, upcoming, ""
	FollowUpInDays      int         `json:"followUpInDays,omitempty"` // negative once it is overdue
	Deadline            string      `json:"deadline,omitempty"`
	DeadlineInDays      int         `json:"deadlineInDays,omitempty"` // negative once it has passed
	LastChecked         string      `json:"lastChecked,omitempty"`
	UpdatedAt           string      `json:"updatedAt,omitempty"`
	PostingStatus       string      `json:"postingStatus,omitempty"`
	PostingState        string      `json:"postingState,omitempty"` // PostingOpen, PostingClosed, or "" when unknown
	NeedsCheck          bool        `json:"needsCheck"`
	Source              string      `json:"source,omitempty"`
	Contact             string      `json:"contact,omitempty"`
	NextAction          string      `json:"nextAction,omitempty"`
	ResumeVersion       string      `json:"resumeVersion,omitempty"`
	ResumeVariant       string      `json:"resumeVariant,omitempty"`
	Feeling             string      `json:"feeling,omitempty"`
	Notes               string      `json:"notes,omitempty"`
	FitNotes            string      `json:"fitNotes,omitempty"`
	GapsQuestions       string      `json:"gapsQuestions,omitempty"`
	SkillsRequired      string      `json:"skillsRequired,omitempty"`
	SkillsPreferred     string      `json:"skillsPreferred,omitempty"`
	Responsibilities    string      `json:"responsibilities,omitempty"`
	Benefits            string      `json:"benefits,omitempty"`
	ExperienceRequired  string      `json:"experienceRequired,omitempty"`
	EducationReq        string      `json:"educationReq,omitempty"`
	MatchedSkillsCount  int         `json:"matchedSkillsCount"`
	MissingSkillsCount  int         `json:"missingSkillsCount"`
	MatchedSkills       []string    `json:"matchedSkills,omitempty"` // required skills the profile has, in full or in part
	MissingSkills       []string    `json:"missingSkills,omitempty"` // required skills the profile lacks
	HasTailoredResume   bool        `json:"hasTailoredResume"`
	LatestResumeDocID   int64       `json:"latestResumeDocId,omitempty"`
	InterviewCount      int         `json:"interviewCount"`
	NextInterviewAt     string      `json:"nextInterviewAt,omitempty"`
	Dismissed           bool        `json:"dismissed"`
}

// JobBrief is a job in one line, for an assistant's lists: a full record is some
// 2.5 KB, mostly the posting's prose.
type JobBrief struct {
	ID          int64  `json:"id"`
	Company     string `json:"company"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	Priority    string `json:"priority,omitempty"`
	Score       int    `json:"score"`
	Salary      string `json:"salary,omitempty"`
	Location    string `json:"location,omitempty"`
	AppliedDate string `json:"appliedDate,omitempty"`
	FollowUp    string `json:"followUp,omitempty"`
	Deadline    string `json:"deadline,omitempty"`
	Interview   string `json:"nextInterviewAt,omitempty"`
	Next        string `json:"nextAction,omitempty"`
	URL         string `json:"url,omitempty"`
}

// BriefJobs shortens a list of jobs.
func BriefJobs(list []Job) []JobBrief {
	out := make([]JobBrief, 0, len(list))
	for _, j := range list {
		out = append(out, JobBrief{
			ID: j.ID, Company: j.Company, Title: j.Title, Status: j.Status, Priority: j.Priority, Score: j.Score,
			Salary: j.SalaryDisplay, Location: j.Location, AppliedDate: j.AppliedDate, FollowUp: j.FollowUpDate,
			Deadline: j.Deadline, Interview: j.NextInterviewAt, Next: j.NextAction, URL: j.URL,
		})
	}
	return out
}

// Application holds the tracker row for a job.
type Application struct {
	ID            int64  `json:"id"`
	JobID         int64  `json:"jobId"`
	Status        string `json:"status"`
	AppliedDate   string `json:"appliedDate"`
	FollowUpDate  string `json:"followUpDate"`
	Contact       string `json:"contact"`
	Notes         string `json:"notes"`
	Feeling       string `json:"feeling"`
	FeelingNotes  string `json:"feelingNotes"`
	ResumeVariant string `json:"resumeVariant"`
	UpdatedAt     string `json:"updatedAt"`
}

// Interview is one scheduled or completed interview round.
type Interview struct {
	ID            int64  `json:"id"`
	ApplicationID int64  `json:"applicationId"`
	ScheduledAt   string `json:"scheduledAt"`
	Kind          string `json:"kind"`
	Interviewer   string `json:"interviewer"`
	Outcome       string `json:"outcome"`
	Notes         string `json:"notes"`
	UpdatedAt     string `json:"updatedAt"`
}

// Communication is one email/LinkedIn/phone/note log entry.
type Communication struct {
	ID            int64  `json:"id"`
	ApplicationID int64  `json:"applicationId"`
	OccurredAt    string `json:"occurredAt"`
	Channel       string `json:"channel"`
	Direction     string `json:"direction"`
	Contact       string `json:"contact"`
	Notes         string `json:"notes"`
	UpdatedAt     string `json:"updatedAt"`
}

// Document is a saved tailored résumé or cover letter draft.
type Document struct {
	ID            int64  `json:"id"`
	ApplicationID int64  `json:"applicationId"`
	Kind          string `json:"kind"` // Resume or Cover letter
	Title         string `json:"title"`
	Content       string `json:"content"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

// AppEvent is an audit event in the application timeline.
type AppEvent struct {
	ID            int64  `json:"id"`
	ApplicationID int64  `json:"applicationId"`
	OccurredAt    string `json:"occurredAt"`
	Kind          string `json:"kind"`
	Detail        string `json:"detail"`
}

// ApplicationLog is the editable post-application research & reflection record.
type ApplicationLog struct {
	JobID          int64  `json:"jobId"`
	CompanySummary string `json:"companySummary"`
	JobSummary     string `json:"jobSummary"`
	FitNotes       string `json:"fitNotes"`
	Notes          string `json:"notes"`
	Sources        string `json:"sources"`
	UpdatedAt      string `json:"updatedAt"`
}

// SubmittedFileInfo describes a frozen uploaded file attached to a submission.
type SubmittedFileInfo struct {
	SubmissionID int64  `json:"submissionId"`
	Kind         string `json:"kind"`
	Filename     string `json:"filename"`
	SizeBytes    int    `json:"sizeBytes"`
}

// Submission is an immutable archived submission snapshot.
type Submission struct {
	ID            int64               `json:"id"`
	JobID         int64               `json:"jobId"`
	SubmissionKey string              `json:"submissionKey"`
	SubmittedAt   string              `json:"submittedAt"`
	RecordedAt    string              `json:"recordedAt"`
	Confirmation  string              `json:"confirmation"`
	ResumeName    string              `json:"resumeName"`
	ResumeText    string              `json:"resumeText"`
	LetterName    string              `json:"letterName"`
	LetterText    string              `json:"letterText"`
	Answers       string              `json:"answers"`
	Files         []SubmittedFileInfo `json:"files,omitempty"`
}

// PostingCheck is a recorded liveness check for a posting URL.
type PostingCheck struct {
	ID         int64  `json:"id"`
	JobID      int64  `json:"jobId"`
	PostingURL string `json:"postingUrl"`
	CheckedAt  string `json:"checkedAt"`
	Result     string `json:"result"`
	Evidence   string `json:"evidence"`
}

// FormProgress tracks an outstanding browser action & employer form URL.
type FormProgress struct {
	JobID   int64  `json:"jobId"`
	Action  string `json:"action"`
	FormURL string `json:"formUrl"`
}

// ScreeningQuestion is a reusable employer/general screening question.
type ScreeningQuestion struct {
	ID     int64  `json:"id"`
	Prompt string `json:"prompt"`
	Scope  string `json:"scope"`
	Answer string `json:"answer"`
}

// ApplicationAnswer is an exact Q&A recorded for a specific job application.
type ApplicationAnswer struct {
	ID       int64  `json:"id"`
	JobID    int64  `json:"jobId"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

// CompanyInfo is structured company dossier metadata.
type CompanyInfo struct {
	Name        string `json:"name"`
	HQCity      string `json:"hqCity"`
	HQRegion    string `json:"hqRegion"`
	HQCountry   string `json:"hqCountry"`
	SizeBand    string `json:"sizeBand"`
	Ownership   string `json:"ownership"`
	FoundedYear int    `json:"foundedYear,omitempty"`
	Website     string `json:"website"`
	Notes       string `json:"notes"`
}

// JobLocation is one structured remote/office eligibility location.
type JobLocation struct {
	Kind    string `json:"kind"`
	Country string `json:"country"`
	Region  string `json:"region"`
	City    string `json:"city"`
}

// JobRequirement is one structured skill/requirement extracted from a posting.
type JobRequirement struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Required bool   `json:"required"`
	Years    int    `json:"years,omitempty"`
	OwnerHas string `json:"ownerHas,omitempty"`
}

// CredentialMeta is safe non-secret metadata for a stored employer portal login.
type CredentialMeta struct {
	ID         int64  `json:"id"`
	SiteOrigin string `json:"siteOrigin"`
	Username   string `json:"username"`
	SiteName   string `json:"siteName"`
	JobID      int64  `json:"jobId,omitempty"`
	Notes      string `json:"notes"`
	UpdatedAt  string `json:"updatedAt"`
}

// PrepExample is a matching bullet from the user's profile for interview prep.
type PrepExample struct {
	EntryID int64  `json:"entryId"`
	Source  string `json:"source"`
	Bullet  string `json:"bullet"`
	Score   int    `json:"score"`
}

// InterviewPrep holds round-specific prompts and matching profile stories.
type InterviewPrep struct {
	Round     string        `json:"round"`
	Scheduled string        `json:"scheduled,omitempty"`
	Questions []string      `json:"questions"`
	Examples  []PrepExample `json:"examples"`

	AvailableRounds []string         `json:"availableRounds,omitempty"`
	Submissions     []PrepSubmission `json:"submissions,omitempty"` // every submission, newest first
	// Submission is what was sent. Only BuildInterviewPrep sets it: a JobDetail
	// already carries every submission in full.
	Submission *Submission `json:"submission,omitempty"`
}

// PrepSubmission names one submission to choose from.
type PrepSubmission struct {
	ID          int64  `json:"id"`
	SubmittedAt string `json:"submittedAt"`
	ResumeName  string `json:"resumeName,omitempty"`
}

// JobDetail is the complete data package for the Slide-Over Drawer & /jobs/{id} Workspace.
type JobDetail struct {
	Job             Job                 `json:"job"`
	Application     *Application        `json:"application,omitempty"`
	Interviews      []Interview         `json:"interviews"`
	Communications  []Communication     `json:"communications"`
	Documents       []Document          `json:"documents"`
	Events          []AppEvent          `json:"events"`
	Log             *ApplicationLog     `json:"log,omitempty"`
	Submissions     []Submission        `json:"submissions"`
	PostingChecks   []PostingCheck      `json:"postingChecks"`
	FormProgress    *FormProgress       `json:"formProgress,omitempty"`
	ScreeningQs     []ScreeningQuestion `json:"screeningQuestions"`
	Answers         []ApplicationAnswer `json:"answers"`
	AnswersComplete bool                `json:"answersComplete"`
	Company         *CompanyInfo        `json:"company,omitempty"`
	Locations       []JobLocation       `json:"locations"`
	Requirements    []JobRequirement    `json:"requirements"`
	Credentials     []CredentialMeta    `json:"credentials"`
	BaseResume      string              `json:"baseResume"`
	ResumeCheck     *ResumeCheck        `json:"resumeCheck,omitempty"`
	StandingAnswers map[string]string   `json:"standingAnswers"`
	Prep            InterviewPrep       `json:"prep"`
	DuplicateJobIDs []int64             `json:"duplicateJobIds,omitempty"`
	YearsMin        *int                `json:"yearsMin,omitempty"`
	DegreeLevel     string              `json:"degreeLevel,omitempty"`
	SeniorityLevel  string              `json:"seniorityLevel,omitempty"`
}

// HubStats summarizes live Job Search OS metrics for /hub and the board summary strip.
type HubStats struct {
	TotalLeads        int `json:"totalLeads"`
	ActivePipeline    int `json:"activePipeline"` // Preparing + Applied + Screening + Interviewing + Offer
	Preparing         int `json:"preparing"`
	Applied           int `json:"applied"`
	Screening         int `json:"screening"`
	Interviewing      int `json:"interviewing"`
	Offers            int `json:"offers"`
	OverdueFollowUps  int `json:"overdueFollowUps"`
	DueThisWeek       int `json:"dueThisWeek"`
	UpcomingInterview int `json:"upcomingInterviews"`
	UnreviewedLeads   int `json:"unreviewedLeads"`
}

// FilterQuery describes Jira filter bar query parameters shared by Board & List.
type FilterQuery struct {
	Q               string `json:"q,omitempty"`
	Stage           string `json:"stage,omitempty"`           // leads, preparing, applied, screening, interviewing, closed
	Status          string `json:"status,omitempty"`          // exact status
	WorkArrangement string `json:"workArrangement,omitempty"` // remote, hybrid, office, none
	Priority        string `json:"priority,omitempty"`        // High, Medium, Low
	Industry        string `json:"industry,omitempty"`
	MinScore        int    `json:"minScore,omitempty"`
	FollowUp        string `json:"followUp,omitempty"` // all, overdue, week
	ShowDismissed   bool   `json:"showDismissed,omitempty"`
	Sort            string `json:"sort,omitempty"`      // score, salary, priority, posted, found, deadline, updated, followup, company, title, status
	Direction       string `json:"direction,omitempty"` // asc, desc
	Page            int    `json:"page,omitempty"`
	PageSize        int    `json:"pageSize,omitempty"` // 0 = all
	// StageRows, without a PageSize, keeps the first so many jobs of each stage.
	// A stage it doesn't name gets none. nil keeps every job.
	StageRows map[string]int `json:"stageRows,omitempty"`
}

// QueryResult is the filtered job list plus facet options and summary stats.
type QueryResult struct {
	Jobs       []Job    `json:"jobs"`
	Total      int      `json:"total"`
	Page       int      `json:"page"`
	PageSize   int      `json:"pageSize"`
	TotalPages int      `json:"totalPages"`
	Stats      HubStats `json:"stats"`
	Industries []string `json:"industries"`
	Priorities []string `json:"priorities"`
	// These two cover every match, however few of them Jobs has.
	StageCounts map[string]int `json:"-"`
	IDs         []int64        `json:"-"` // in the order asked for
}

// MCPAuditEntry records one MCP tool invocation for /jobs/data.
type MCPAuditEntry struct {
	ID          int64  `json:"id"`
	At          string `json:"at"`
	TokenPrefix string `json:"tokenPrefix"`
	Tool        string `json:"tool"`
	OK          bool   `json:"ok"`
	DurationMs  int64  `json:"durationMs"`
	Summary     string `json:"summary"`
}

// DataSummary holds DB statistics and recent MCP audit entries for /jobs/data.
type DataSummary struct {
	Jobs           int             `json:"jobs"`
	Applications   int             `json:"applications"`
	Documents      int             `json:"documents"`
	Communications int             `json:"communications"`
	Interviews     int             `json:"interviews"`
	Companies      int             `json:"companies"`
	Requirements   int             `json:"requirements"`
	Submissions    int             `json:"submissions"`
	DBBytes        int64           `json:"dbBytes"`
	MCPAudit       []MCPAuditEntry `json:"mcpAudit"`
}

// --- Workplace, Job Type, Salary & Date Helpers ---

type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

const notStated = "none"

var workplaceChoices = []Choice{
	{Value: "remote", Label: "Remote"},
	{Value: "hybrid", Label: "Hybrid"},
	{Value: "office", Label: "Onsite"},
	{Value: notStated, Label: "Not stated"},
}

var jobTypeChoices = []Choice{
	{Value: "full-time", Label: "Full-time"},
	{Value: "part-time", Label: "Part-time"},
	{Value: "contract", Label: "Contract"},
	{Value: notStated, Label: "Not stated"},
}

var workplaceWords = []struct{ word, value string }{
	{"remote", "remote"}, {"hybrid", "hybrid"},
	{"on-site", "office"}, {"onsite", "office"}, {"on site", "office"},
	{"in-office", "office"}, {"in office", "office"}, {"office", "office"},
}

var uncertainWords = []string{
	"not specified", "not stated", "not confirmed", "not explicitly",
	"not listed", "unclear", "unknown", "to confirm", "verify", "check exact", "tbd",
}

func firstWorkplace(s string) string {
	best, at := "", -1
	for _, w := range workplaceWords {
		if i := strings.Index(s, w.word); i >= 0 && (at < 0 || i < at) {
			best, at = w.value, i
		}
	}
	return best
}

func isUncertain(s string) bool {
	for _, u := range uncertainWords {
		if strings.Contains(s, u) {
			return true
		}
	}
	return false
}

// ClassifyWorkplace parses free-text work_arrangement/location into fixed categories.
func ClassifyWorkplace(arrangement, location string) []string {
	add := func(out []string, v string) []string {
		if v == "" {
			return out
		}
		for _, x := range out {
			if x == v {
				return out
			}
		}
		return append(out, v)
	}
	var out []string
	lead, _, _ := strings.Cut(strings.ToLower(arrangement), ";")
	if !isUncertain(lead) {
		for _, alt := range strings.Split(lead, "/") {
			out = add(out, firstWorkplace(alt))
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, part := range strings.Split(strings.ToLower(location), ";") {
		if !isUncertain(part) {
			for _, alt := range strings.Split(part, "/") {
				out = add(out, firstWorkplace(alt))
			}
		}
	}
	return out
}

// ClassifyJobType parses free-text employment_type/notes into fixed categories.
func ClassifyJobType(employment, notes string) []string {
	e := strings.ToLower(employment)
	var out []string
	if strings.Contains(e, "full-time") || strings.Contains(e, "full time") || strings.Contains(e, "regular") || strings.Contains(e, "permanent") {
		out = append(out, "full-time")
	}
	if strings.Contains(e, "part-time") || strings.Contains(e, "part time") {
		out = append(out, "part-time")
	}
	if strings.Contains(e, "contract") || strings.Contains(e, "b2b") || strings.Contains(e, "freelance") ||
		(strings.TrimSpace(e) == "" && strings.Contains(strings.ToLower(notes), "contract")) {
		out = append(out, "contract")
	}
	return out
}

func choiceLabel(choices []Choice, val string) string {
	for _, c := range choices {
		if c.Value == val {
			return c.Label
		}
	}
	return ""
}

// FormatSalary formats salary_min/max/currency/period cleanly: "$150k–$185k/yr", "$75/hr".
func FormatSalary(minVal, maxVal int, currency, period string) string {
	if minVal <= 0 && maxVal <= 0 {
		return ""
	}
	curr := strings.TrimSpace(currency)
	p := strings.ToLower(strings.TrimSpace(period))
	amount := func(n int) string {
		f := float64(n)
		text := strconv.Itoa(n)
		if f >= 1000 {
			text = strconv.FormatFloat(float64(int(f/100+0.5))/10, 'f', -1, 64) + "k"
		}
		if curr == "" || curr == "USD" {
			return "$" + text
		}
		return text
	}
	var out string
	switch {
	case minVal <= 0:
		out = "up to " + amount(maxVal)
	case maxVal > 0 && maxVal != minVal:
		out = amount(minVal) + "–" + amount(maxVal)
	default:
		out = amount(minVal)
	}
	if curr != "" && curr != "USD" {
		out += " " + curr
	}
	switch p {
	case "hour", "hourly":
		return out + "/hr"
	case "month", "monthly":
		return out + "/mo"
	case "week", "weekly":
		return out + "/wk"
	default:
		return out + "/yr"
	}
}

// PostingNeedsCheck reports whether posting_status needs live verification.
func PostingNeedsCheck(status string) bool {
	s := strings.ToLower(strings.TrimSpace(status))
	if s == "" {
		return true
	}
	for _, w := range []string{"recheck", "unverified", "unconfirmed", "stale", "verify", "inaccessible"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// What a posting's free-text status says about the posting itself.
const (
	PostingOpen   = "open"
	PostingClosed = "closed"
)

// PostingState reads the free text of posting_status. Researchers and agents
// write it in their own words ("Closed", "No longer listed - …", "Open - YC
// page lists Apply"), so it goes by the phrases that decide it. A status that
// asks for a recheck is unknown, whatever else it says.
func PostingState(status string) string {
	s := strings.ToLower(strings.TrimSpace(status))
	if s == "" || strings.HasPrefix(s, "unverified") {
		return ""
	}
	for _, w := range []string{"closed", "no longer", "unavailable", "removed", "taken down", "filled", "expired"} {
		if strings.Contains(s, w) {
			return PostingClosed
		}
	}
	if !PostingNeedsCheck(s) && (strings.HasPrefix(s, "open") || strings.HasPrefix(s, "live") || strings.HasPrefix(s, "active")) {
		return PostingOpen
	}
	return ""
}

// ValidWebURL validates an HTTP(S) URL without embedded credentials.
func ValidWebURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}
	return strings.TrimSpace(b)
}

func parseWhen(raw string) (time.Time, bool, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false, false
	}
	for _, f := range []struct {
		layout  string
		hasTime bool
	}{
		{time.RFC3339, true},
		{"2006-01-02T15:04", true},
		{"2006-01-02 15:04:05", true},
		{time.DateOnly, false},
	} {
		if t, err := time.Parse(f.layout, raw); err == nil && plausibleYear(t) {
			return t, f.hasTime, true
		}
	}
	if len(raw) >= 10 {
		if t, err := time.Parse(time.DateOnly, raw[:10]); err == nil && plausibleYear(t) {
			return t, false, true
		}
	}
	return time.Time{}, false, false
}

// DaysSince returns whole calendar days between isoDate (YYYY-MM-DD) and now.
func DaysSince(isoDate string, now time.Time) (int, bool) {
	t, _, ok := parseWhen(isoDate)
	if !ok {
		return 0, false
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return int(today.Sub(d).Hours() / 24), true
}

// DateAge formats a date with relative age ("Mar 15 · 4d ago").
func DateAge(isoDate string, now time.Time) string {
	t, _, ok := parseWhen(isoDate)
	if !ok {
		return strings.TrimSpace(isoDate)
	}
	days, _ := DaysSince(isoDate, now)
	base := t.Format("Jan 2, 2006")
	switch {
	case days == 0:
		return base + " · today"
	case days == 1:
		return base + " · 1d ago"
	case days > 1 && days < 60:
		return fmt.Sprintf("%s · %dd ago", base, days)
	case days >= 60:
		return fmt.Sprintf("%s · %dmo ago", base, days/30)
	default:
		return base
	}
}

// FollowUpState classifies followUpDate against now for active (non-closed) jobs.
func FollowUpState(followUpDate, status string, now time.Time) string {
	if strings.TrimSpace(followUpDate) == "" || statusStageKind[status] == "closed" {
		return ""
	}
	daysAgo, ok := DaysSince(followUpDate, now)
	if !ok {
		return ""
	}
	// daysAgo > 0 means followUpDate is in the past (overdue)
	// daysAgo == 0 means due today
	// daysAgo >= -7 means due within the next 7 days
	switch {
	case daysAgo > 0:
		return "overdue"
	case daysAgo >= -7:
		return "soon"
	default:
		return "upcoming"
	}
}
