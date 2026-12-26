package ui

import "github.com/monstercameron/GoWebFrameWerks/rpc"

// Job Search OS RPCs (all require an authenticated owner session).
var (
	JobsQuery              = rpc.Query[JobsFilterIn, JobsQueryOut](API, "jobs.query")
	JobsGet                = rpc.Query[int64, JobDetailOut](API, "jobs.get")
	JobsTriage             = rpc.Query[JobsTriageIn, JobsTriageOut](API, "jobs.triage")
	JobsCreate             = rpc.Action[JobCreateIn, int64](API, "jobs.create")
	JobsUpdate             = rpc.Action[JobUpdateIn, struct{}](API, "jobs.update")
	JobsMoveStage          = rpc.Action[JobMoveIn, string](API, "jobs.moveStage")
	JobsBulk               = rpc.Action[JobBulkIn, JobBulkOut](API, "jobs.bulk")
	JobsDismiss            = rpc.Action[JobDismissIn, struct{}](API, "jobs.dismiss")
	JobsCheckPosting       = rpc.Action[JobCheckPostingIn, PostingCheckOut](API, "jobs.checkPosting")
	JobsSaveInterview      = rpc.Action[JobInterviewIn, int64](API, "jobs.saveInterview")
	JobsDeleteInterview    = rpc.Action[int64, struct{}](API, "jobs.deleteInterview")
	JobsSaveComm           = rpc.Action[JobCommIn, int64](API, "jobs.saveComm")
	JobsDeleteComm         = rpc.Action[int64, struct{}](API, "jobs.deleteComm")
	JobsSaveDoc            = rpc.Action[JobDocIn, JobDocSavedOut](API, "jobs.saveDoc")
	JobsDeleteDoc          = rpc.Action[int64, struct{}](API, "jobs.deleteDoc")
	JobsAuditResume        = rpc.Action[JobAuditIn, JobAuditOut](API, "jobs.auditResume")
	JobsSaveLog            = rpc.Action[JobLogIn, struct{}](API, "jobs.saveLog")
	JobsSaveAnswer         = rpc.Action[JobAnswerIn, struct{}](API, "jobs.saveAnswer")
	JobsDeleteAnswer       = rpc.Action[JobAnswerDelIn, struct{}](API, "jobs.deleteAnswer")
	JobsSaveFormProgress   = rpc.Action[JobFormProgIn, struct{}](API, "jobs.saveFormProgress")
	JobsSaveVariant        = rpc.Action[JobVariantIn, struct{}](API, "jobs.saveVariant")
	JobsProfileGet         = rpc.Query[struct{}, JobProfileOut](API, "jobs.profileGet")
	JobsProfileSaveFields  = rpc.Action[map[string]string, struct{}](API, "jobs.profileSaveFields")
	JobsProfileSaveEntry   = rpc.Action[JobProfileEntryDTO, int64](API, "jobs.profileSaveEntry")
	JobsProfileDeleteEntry = rpc.Action[int64, struct{}](API, "jobs.profileDeleteEntry")
	JobsProfileMoveEntry   = rpc.Action[JobProfileMoveIn, struct{}](API, "jobs.profileMoveEntry")
	JobsProfileToBase      = rpc.Action[struct{}, string](API, "jobs.profileToBase")
	JobsSetBaseResume      = rpc.Action[string, ResumeCheckOut](API, "jobs.setBaseResume")
	JobsAnalytics          = rpc.Query[struct{}, JobAnalyticsOut](API, "jobs.analytics")
	JobsReport             = rpc.Query[struct{}, JobReportOut](API, "jobs.report")
	JobsDataSummary        = rpc.Query[struct{}, JobDataSummaryOut](API, "jobs.dataSummary")
	JobsLoadSample         = rpc.Action[struct{}, int](API, "jobs.loadSample")
	JobsWorkbench          = rpc.Query[struct{}, JobWorkbenchOut](API, "jobs.workbench")
	JobsSearchSave         = rpc.Action[EmployerSearchIn, int64](API, "jobs.searchSave")
	JobsSearchCheck        = rpc.Action[int64, int](API, "jobs.searchCheck")
	JobsSearchDelete       = rpc.Action[int64, struct{}](API, "jobs.searchDelete")
	JobsSearchTrack        = rpc.Action[SearchTrackIn, int64](API, "jobs.searchTrack")
	JobsResearchEnqueue    = rpc.Action[ResearchEnqueueIn, int](API, "jobs.researchEnqueue")

	JobsToday       = rpc.Query[JobsTodayIn, JobsTodayOut](API, "jobs.today")
	JobsTodayAction = rpc.Action[TodayActionIn, bool](API, "jobs.todayAction")

	JobsPick                  = rpc.Query[JobsPickIn, JobsPickOut](API, "jobs.pick")
	JobsWorkflow              = rpc.Query[JobsWorkflowIn, JobsWorkflowOut](API, "jobs.workflow")
	JobsSaveScreeningAnswer   = rpc.Action[SaveScreeningAnswerIn, int64](API, "jobs.saveScreeningAnswer") // returns the question's ID
	JobsLinkScreeningQuestion = rpc.Action[LinkScreeningQuestionIn, bool](API, "jobs.linkScreeningQuestion")
	// JobsImportEmployerMail returns false when that message was already recorded.
	JobsImportEmployerMail = rpc.Action[ImportEmployerMailIn, bool](API, "jobs.importEmployerMail")
	// JobsCompleteAnswers returns the state it saved.
	JobsCompleteAnswers = rpc.Action[JobCompleteAnswersIn, bool](API, "jobs.completeAnswers")

	JobsPrep = rpc.Query[JobPrepIn, JobPrepOut](API, "jobs.prep")
)

// --- Shared Stages Metadata (WASM-safe) ---

type jobStageInfo struct {
	ID            string
	Label         string
	DefaultStatus string
	Tone          string // neutral, amber, emerald, rose
}

var jobStages = []jobStageInfo{
	{ID: "leads", Label: "Leads", DefaultStatus: "Research", Tone: "neutral"},
	{ID: "preparing", Label: "Preparing", DefaultStatus: "Preparing", Tone: "amber"},
	{ID: "applied", Label: "Applied", DefaultStatus: "Applied", Tone: "emerald"},
	{ID: "screening", Label: "Screening", DefaultStatus: "Screening", Tone: "emerald"},
	{ID: "interviewing", Label: "Interviewing", DefaultStatus: "Interviewing", Tone: "emerald"},
	{ID: "closed", Label: "Offer / Closed", DefaultStatus: "Closed", Tone: "rose"},
}

var allJobStatuses = []string{
	"Research", "Interested", "Preparing", "Applied", "Screening", "Interviewing",
	"Offer", "Accepted", "Rejected", "Withdrawn", "Closed",
}

// --- Query / Filter / Summary DTOs ---

type JobsFilterIn struct {
	Q               string `json:"q,omitempty"`
	Stage           string `json:"stage,omitempty"`
	Status          string `json:"status,omitempty"`
	WorkArrangement string `json:"workArrangement,omitempty"`
	Priority        string `json:"priority,omitempty"`
	Industry        string `json:"industry,omitempty"`
	MinScore        int    `json:"minScore,omitempty"`
	FollowUp        string `json:"followUp,omitempty"`
	ShowDismissed   bool   `json:"showDismissed,omitempty"`
	Sort            string `json:"sort,omitempty"`
	Direction       string `json:"direction,omitempty"`
	Page            int    `json:"page,omitempty"`
	PageSize        int    `json:"pageSize,omitempty"`
	// StageRows, without a PageSize, is how many jobs to send of each stage. The
	// Board asks for the cards it draws; nil sends every job.
	StageRows map[string]int `json:"stageRows,omitempty"`
}

type JobsStatsOut struct {
	TotalLeads        int `json:"totalLeads"`
	ActivePipeline    int `json:"activePipeline"`
	Preparing         int `json:"preparing"`
	Applied           int `json:"applied"`
	Screening         int `json:"screening"`
	Interviewing      int `json:"interviewing"`
	Offers            int `json:"offers"`
	OverdueFollowUps  int `json:"overdueFollowUps"`
	DueThisWeek       int `json:"dueThisWeek"`
	UpcomingInterview int `json:"upcomingInterviews"`
	UnreviewedLeads   int `json:"unreviewedLeads"`
	TodayOpen         int `json:"todayOpen"` // what is open on Today; only the Board asks for it
}

// ScorePartOut is one part of a score. A card of the Board or the List has only
// what its mark draws: every share, and the name of the lowest.
type ScorePartOut struct {
	Key   string `json:"key,omitempty"`
	Label string `json:"label,omitempty"`
	Got   int    `json:"got,omitempty"`
	Max   int    `json:"max,omitempty"`
	Pct   int    `json:"pct"`
}

type JobCardOut struct {
	ID                  int64          `json:"id"`
	Company             string         `json:"company,omitempty"`
	Title               string         `json:"title,omitempty"`
	Category            string         `json:"category,omitempty"`
	Industry            string         `json:"industry,omitempty"`
	Location            string         `json:"location,omitempty"`
	LocationEligibility string         `json:"locationEligibility,omitempty"`
	URL                 string         `json:"url,omitempty"`
	Status              string         `json:"status,omitempty"`
	Stage               string         `json:"stage,omitempty"`
	Priority            string         `json:"priority,omitempty"`
	WorkArrangement     string         `json:"workArrangement,omitempty"`
	WorkBadges          []string       `json:"workBadges,omitempty"`
	EmploymentType      string         `json:"employmentType,omitempty"`
	Seniority           string         `json:"seniority,omitempty"`
	SalaryDisplay       string         `json:"salaryDisplay,omitempty"`
	PayAnnual           int            `json:"payAnnual,omitempty"`
	CompensationNotes   string         `json:"compensationNotes,omitempty"`
	HasScore            bool           `json:"hasScore,omitempty"`
	Score               int            `json:"score,omitempty"`
	ScoreParts          []ScorePartOut `json:"scoreParts,omitempty"`
	ScoreConfidence     string         `json:"scoreConfidence,omitempty"`
	ScoreExplanation    string         `json:"scoreExplanation,omitempty"`
	ScoreAsOf           string         `json:"scoreAsOf,omitempty"`
	WeakPart            string         `json:"weakPart,omitempty"`
	DateFound           string         `json:"dateFound,omitempty"`
	PostingDate         string         `json:"postingDate,omitempty"`
	PostedAge           string         `json:"postedAge,omitempty"`
	AppliedDate         string         `json:"appliedDate,omitempty"`
	DaysSinceApplied    int            `json:"daysSinceApplied,omitempty"`
	FollowUpDate        string         `json:"followUpDate,omitempty"`
	FollowUpState       string         `json:"followUpState,omitempty"`
	FollowUpInDays      int            `json:"followUpInDays,omitempty"` // negative once it is overdue
	DeadlineInDays      int            `json:"deadlineInDays,omitempty"` // negative once it has passed; 0 also without a deadline
	Deadline            string         `json:"deadline,omitempty"`
	UpdatedAt           string         `json:"updatedAt,omitempty"`
	PostingStatus       string         `json:"postingStatus,omitempty"`
	PostingState        string         `json:"postingState,omitempty"` // open, closed, or "" when unknown
	NeedsCheck          bool           `json:"needsCheck,omitempty"`
	Source              string         `json:"source,omitempty"`
	Contact             string         `json:"contact,omitempty"`
	NextAction          string         `json:"nextAction,omitempty"`
	ResumeVariant       string         `json:"resumeVariant,omitempty"`
	Feeling             string         `json:"feeling,omitempty"`
	Notes               string         `json:"notes,omitempty"`
	FitNotes            string         `json:"fitNotes,omitempty"`
	GapsQuestions       string         `json:"gapsQuestions,omitempty"`
	SkillsRequired      string         `json:"skillsRequired,omitempty"`
	SkillsPreferred     string         `json:"skillsPreferred,omitempty"`
	Responsibilities    string         `json:"responsibilities,omitempty"`
	Benefits            string         `json:"benefits,omitempty"`
	ExperienceRequired  string         `json:"experienceRequired,omitempty"`
	EducationReq        string         `json:"educationReq,omitempty"`
	MatchedSkillsCount  int            `json:"matchedSkillsCount,omitempty"`
	MissingSkillsCount  int            `json:"missingSkillsCount,omitempty"`
	MatchedSkills       []string       `json:"matchedSkills,omitempty"`
	MissingSkills       []string       `json:"missingSkills,omitempty"`
	HasTailoredResume   bool           `json:"hasTailoredResume,omitempty"`
	LatestResumeDocID   int64          `json:"latestResumeDocId,omitempty"`
	InterviewCount      int            `json:"interviewCount,omitempty"`
	NextInterviewAt     string         `json:"nextInterviewAt,omitempty"`
	Dismissed           bool           `json:"dismissed,omitempty"`
}

// JobsQueryOut has the cards a page draws, and the numbers of all the rest.
type JobsQueryOut struct {
	Jobs       []JobCardOut `json:"jobs"`
	Total      int          `json:"total"`
	Page       int          `json:"page"`
	PageSize   int          `json:"pageSize"`
	TotalPages int          `json:"totalPages"`
	Stats      JobsStatsOut `json:"stats"`
	// IDs, with a PageSize, are all that match, in order. The List counts, pages
	// and selects by them, and asks for the cards of a page when it is opened.
	IDs []int64 `json:"ids,omitempty"`
	// StageCounts, with StageRows, is how many match in each stage.
	StageCounts map[string]int `json:"stageCounts,omitempty"`
}

type JobsTriageIn struct {
	Stage       string `json:"stage,omitempty"` // "" or all, new, interested, preparing
	Q           string `json:"q,omitempty"`
	Arrangement string `json:"arrangement,omitempty"` // remote, hybrid, office, or none when not stated
	Industry    string `json:"industry,omitempty"`
	Priority    string `json:"priority,omitempty"`
	MinScore    int    `json:"minScore,omitempty"`
	Sort        string `json:"sort,omitempty"` // "" or score, posted, found, deadline, company, title
	Limit       int    `json:"limit,omitempty"`
}

type JobsTriageOut struct {
	Jobs   []JobCardOut   `json:"jobs"`   // the first of the stage, as many as Limit says
	Total  int            `json:"total"`  // all of the stage
	Counts map[string]int `json:"counts"` // after the filters: all, new, interested, preparing
	// The values each filter can take, over the whole queue: choosing one
	// doesn't empty the others.
	Arrangements []string `json:"arrangements"`
	Industries   []string `json:"industries"`
	Priorities   []string `json:"priorities"`
}

// --- Detail Workspace DTOs ---

type JobAppOut struct {
	ID            int64  `json:"id"`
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

type JobInterviewOut struct {
	ID          int64  `json:"id"`
	ScheduledAt string `json:"scheduledAt"`
	Kind        string `json:"kind"`
	Interviewer string `json:"interviewer"`
	Outcome     string `json:"outcome"`
	Notes       string `json:"notes"`
}

type JobCommOut struct {
	ID         int64  `json:"id"`
	OccurredAt string `json:"occurredAt"`
	Channel    string `json:"channel"`
	Direction  string `json:"direction"`
	Contact    string `json:"contact"`
	Notes      string `json:"notes"`
}

type JobDocOut struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	UpdatedAt string `json:"updatedAt"`
}

type JobEventOut struct {
	ID         int64  `json:"id"`
	OccurredAt string `json:"occurredAt"`
	Kind       string `json:"kind"`
	Detail     string `json:"detail"`
}

type JobLogOut struct {
	CompanySummary string `json:"companySummary"`
	JobSummary     string `json:"jobSummary"`
	FitNotes       string `json:"fitNotes"`
	Notes          string `json:"notes"`
	Sources        string `json:"sources"`
	UpdatedAt      string `json:"updatedAt"`
}

// JobSubmittedFileOut is a file as it was sent to an employer. DownloadURL
// works for the signed-in owner.
type JobSubmittedFileOut struct {
	SubmissionID int64  `json:"submissionId"`
	Kind         string `json:"kind"` // resume or letter
	Filename     string `json:"filename"`
	SizeBytes    int    `json:"sizeBytes"`
	DownloadURL  string `json:"downloadUrl"`
}

// JobSubmissionOut is what was sent, frozen at the time.
type JobSubmissionOut struct {
	ID            int64                 `json:"id"`
	SubmissionKey string                `json:"submissionKey"`
	SubmittedAt   string                `json:"submittedAt"`
	Confirmation  string                `json:"confirmation"`
	ResumeName    string                `json:"resumeName"`
	ResumeText    string                `json:"resumeText,omitempty"`
	LetterName    string                `json:"letterName"`
	LetterText    string                `json:"letterText,omitempty"`
	Answers       string                `json:"answers"`
	Files         []JobSubmittedFileOut `json:"files,omitempty"`
}

type PostingCheckOut struct {
	ID         int64  `json:"id"`
	CheckedAt  string `json:"checkedAt"`
	Result     string `json:"result"`
	Evidence   string `json:"evidence"`
	PostingURL string `json:"postingUrl"`
}

type JobCompanyOut struct {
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

type JobReqOut struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Required bool   `json:"required"`
	Years    int    `json:"years,omitempty"`
	OwnerHas string `json:"ownerHas,omitempty"`
}

type JobCredMetaOut struct {
	ID         int64  `json:"id"`
	SiteOrigin string `json:"siteOrigin"`
	Username   string `json:"username"`
	SiteName   string `json:"siteName"`
	Notes      string `json:"notes"`
}

type JobAnswerOut struct {
	ID       int64  `json:"id"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

type JobPrepExampleOut struct {
	Source string `json:"source"`
	Bullet string `json:"bullet"`
	Score  int    `json:"score"`
}

type JobPrepIn struct {
	JobID        int64  `json:"jobId"`
	Round        string `json:"round,omitempty"`        // from AvailableRounds; "" follows the next interview
	SubmissionID int64  `json:"submissionId,omitempty"` // 0 picks the newest
}

// PrepSubmissionOut names one submission to choose from.
type PrepSubmissionOut struct {
	ID          int64  `json:"id"`
	SubmittedAt string `json:"submittedAt"`
	ResumeName  string `json:"resumeName,omitempty"`
}

type JobPrepOut struct {
	Round     string              `json:"round"`
	Scheduled string              `json:"scheduled,omitempty"`
	Questions []string            `json:"questions"`
	Examples  []JobPrepExampleOut `json:"examples"`

	AvailableRounds []string            `json:"availableRounds"`
	Submissions     []PrepSubmissionOut `json:"submissions"`          // newest first
	Submission      *JobSubmissionOut   `json:"submission,omitempty"` // the chosen one; nil when nothing was sent
}

// SkillCountOut is for wording such as "two of Go, Rust and C++": how many of
// them are asked for, and how many the résumé shows.
type SkillCountOut struct {
	Minimum int `json:"minimum"`
	Matched int `json:"matched"`
}

type ReqEvidenceOut struct {
	Requirement   string         `json:"requirement"`
	Priority      string         `json:"priority"`
	Status        string         `json:"status"`
	Snippet       string         `json:"snippet,omitempty"`
	Note          string         `json:"note,omitempty"` // why a person has to look
	Count         *SkillCountOut `json:"count,omitempty"`
	ContextFields []string       `json:"contextFields,omitempty"` // named there, which shows no experience with it
}

type ResumeCheckOut struct {
	OK                 bool             `json:"ok"`
	Errors             []string         `json:"errors"`
	Warnings           []string         `json:"warnings"`
	Passes             []string         `json:"passes"`
	Words              int              `json:"words"`
	Pages              int              `json:"pages"`
	MatchedSkills      []string         `json:"matchedSkills"`
	MissingInProfile   []string         `json:"missingInProfile"`
	MissingNotProfile  []string         `json:"missingNotProfile"`
	PreferredMatched   []string         `json:"preferredMatched"`
	PreferredInProfile []string         `json:"preferredInProfile"`
	RequiredFound      int              `json:"requiredFound"`
	RequiredTotal      int              `json:"requiredTotal"`
	PreferredFound     int              `json:"preferredFound"`
	PreferredTotal     int              `json:"preferredTotal"`
	Requirements       []ReqEvidenceOut `json:"requirements"`
}

type ResumeDiffItemOut struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type JobDetailOut struct {
	Job             JobCardOut          `json:"job"`
	Application     *JobAppOut          `json:"application,omitempty"`
	Interviews      []JobInterviewOut   `json:"interviews"`
	Communications  []JobCommOut        `json:"communications"`
	Documents       []JobDocOut         `json:"documents"`
	Events          []JobEventOut       `json:"events"`
	Log             *JobLogOut          `json:"log,omitempty"`
	Submissions     []JobSubmissionOut  `json:"submissions"`
	PostingChecks   []PostingCheckOut   `json:"postingChecks"`
	FormAction      string              `json:"formAction,omitempty"`
	FormURL         string              `json:"formUrl,omitempty"`
	Answers         []JobAnswerOut      `json:"answers"`
	AnswersComplete bool                `json:"answersComplete"`
	Company         *JobCompanyOut      `json:"company,omitempty"`
	Requirements    []JobReqOut         `json:"requirements"`
	Credentials     []JobCredMetaOut    `json:"credentials"`
	BaseResume      string              `json:"baseResume"`
	ResumeCheck     *ResumeCheckOut     `json:"resumeCheck,omitempty"`
	ResumeDiff      []ResumeDiffItemOut `json:"resumeDiff,omitempty"`
	StandingAnswers map[string]string   `json:"standingAnswers"`
	Prep            JobPrepOut          `json:"prep"`
	DuplicateJobIDs []int64             `json:"duplicateJobIds,omitempty"`
	DuplicateJobs   []LinkedJobOut      `json:"duplicateJobs,omitempty"` // the same, with their names
}

// --- Mutation Inputs ---

type JobCreateIn struct {
	Company         string `json:"company"`
	Title           string `json:"title"`
	URL             string `json:"url"`
	Location        string `json:"location,omitempty"`
	Industry        string `json:"industry,omitempty"`
	WorkArrangement string `json:"workArrangement,omitempty"`
	Priority        string `json:"priority,omitempty"`
	Status          string `json:"status,omitempty"`
	SalaryMin       int    `json:"salaryMin,omitempty"`
	SalaryMax       int    `json:"salaryMax,omitempty"`
	SalaryPeriod    string `json:"salaryPeriod,omitempty"`
	SkillsRequired  string `json:"skillsRequired,omitempty"`
	Notes           string `json:"notes,omitempty"`
	NextAction      string `json:"nextAction,omitempty"`
	Deadline        string `json:"deadline,omitempty"` // YYYY-MM-DD
}

type JobUpdateIn struct {
	JobID         int64   `json:"jobId"`
	Status        *string `json:"status,omitempty"`
	Priority      *string `json:"priority,omitempty"`
	AppliedDate   *string `json:"appliedDate,omitempty"`
	FollowUpDate  *string `json:"followUpDate,omitempty"`
	NextAction    *string `json:"nextAction,omitempty"`
	Contact       *string `json:"contact,omitempty"`
	Notes         *string `json:"notes,omitempty"`
	Feeling       *string `json:"feeling,omitempty"`
	FeelingNotes  *string `json:"feelingNotes,omitempty"`
	ResumeVariant *string `json:"resumeVariant,omitempty"`
	Deadline      *string `json:"deadline,omitempty"` // YYYY-MM-DD; "" clears it
}

type JobMoveIn struct {
	JobID  int64  `json:"jobId"`
	Target string `json:"target"` // stage ID or exact status
}

type JobBulkIn struct {
	IDs    []int64 `json:"ids"`
	Action string  `json:"action"` // stage, priority, dismiss, restore, followup (days from today)
	Value  string  `json:"value"`
}

// JobBulkOut says how many jobs were changed and how they stood before: their
// ID, status, priority, two dates, and whether they were dismissed.
type JobBulkOut struct {
	Changed int          `json:"changed"`
	Before  []JobCardOut `json:"before"`
}

type JobDismissIn struct {
	JobID   int64 `json:"jobId"`
	Dismiss bool  `json:"dismiss"`
}

type JobCheckPostingIn struct {
	JobID  int64  `json:"jobId"`
	Result string `json:"result"` // "Check" or Open/Closed/Unverified
	Note   string `json:"note,omitempty"`
}

type JobInterviewIn struct {
	JobID       int64  `json:"jobId"`
	RecordID    int64  `json:"recordId,omitempty"`
	ScheduledAt string `json:"scheduledAt"`
	Kind        string `json:"kind"`
	Interviewer string `json:"interviewer"`
	Outcome     string `json:"outcome"`
	Notes       string `json:"notes"`
}

type JobCommIn struct {
	JobID      int64  `json:"jobId"`
	RecordID   int64  `json:"recordId,omitempty"`
	OccurredAt string `json:"occurredAt"`
	Channel    string `json:"channel"`
	Direction  string `json:"direction"`
	Contact    string `json:"contact"`
	Notes      string `json:"notes"`
}

type JobDocIn struct {
	JobID    int64  `json:"jobId"`
	RecordID int64  `json:"recordId,omitempty"`
	Kind     string `json:"kind"` // Resume (the default) or Cover letter
	Title    string `json:"title"`
	Content  string `json:"content"`
	Variant  string `json:"variant,omitempty"`
}

type JobDocSavedOut struct {
	DocumentID int64               `json:"documentId"`
	Check      ResumeCheckOut      `json:"check"` // OK and otherwise empty for a cover letter
	Diff       []ResumeDiffItemOut `json:"diff"`
}

type JobAuditIn struct {
	JobID   int64  `json:"jobId"` // 0 checks against the profile alone
	Kind    string `json:"kind,omitempty"`
	Content string `json:"content"`
}

type JobAuditOut struct {
	Check ResumeCheckOut      `json:"check"`
	Diff  []ResumeDiffItemOut `json:"diff"`
}

type JobLogIn struct {
	JobID          int64  `json:"jobId"`
	CompanySummary string `json:"companySummary"`
	JobSummary     string `json:"jobSummary"`
	FitNotes       string `json:"fitNotes"`
	Notes          string `json:"notes"`
	Sources        string `json:"sources"`
}

type JobAnswerIn struct {
	JobID    int64  `json:"jobId"`
	RecordID int64  `json:"recordId,omitempty"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

type JobAnswerDelIn struct {
	JobID    int64 `json:"jobId"`
	RecordID int64 `json:"recordId"`
}

type JobFormProgIn struct {
	JobID   int64  `json:"jobId"`
	Action  string `json:"action"`
	FormURL string `json:"formUrl"`
}

type JobVariantIn struct {
	JobID   int64  `json:"jobId"`
	Variant string `json:"variant"`
}

// --- Profile DTOs ---

type JobProfileFieldDTO struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Hint  string `json:"hint,omitempty"`
	Group string `json:"group"`
	Type  string `json:"type,omitempty"`
	Long  bool   `json:"long,omitempty"`
	Value string `json:"value"`
}

type JobProfileEntryDTO struct {
	ID       int64  `json:"id"`
	Section  string `json:"section"`
	Title    string `json:"title"`
	Org      string `json:"org"`
	Place    string `json:"place"`
	Start    string `json:"start"`
	End      string `json:"end"`
	URL      string `json:"url"`
	Bullets  string `json:"bullets"`
	OnResume bool   `json:"onResume"`
}

type JobProfileMoveIn struct {
	ID  int64  `json:"id"`
	Dir string `json:"dir"` // up or down
}

type JobProfileOut struct {
	Basics        []JobProfileFieldDTO `json:"basics"`
	Summary       []JobProfileFieldDTO `json:"summary"`
	Search        []JobProfileFieldDTO `json:"search"`
	Accuracy      []JobProfileFieldDTO `json:"accuracy"`
	Experience    []JobProfileEntryDTO `json:"experience"`
	Skills        []JobProfileEntryDTO `json:"skills"`
	Projects      []JobProfileEntryDTO `json:"projects"`
	Education     []JobProfileEntryDTO `json:"education"`
	AccuracyNotes []string             `json:"accuracyNotes"`
	GeneratedText string               `json:"generatedText"`
	BaseResume    string               `json:"baseResume"`
	BaseCheck     ResumeCheckOut       `json:"baseCheck"`
}

// --- Analytics DTOs ---

type FunnelStepOut struct {
	Label      string  `json:"label"`
	Count      int     `json:"count"`
	ShareOfTop float64 `json:"shareOfTop"`
	SharePrev  string  `json:"sharePrev"`
}

type WeeklyPointOut struct {
	WeekStart string `json:"weekStart"`
	Label     string `json:"label"`
	Count     int    `json:"count"`
}

type ScoreBandOut struct {
	Label   string `json:"label"`
	Low     int    `json:"low"`
	Count   int    `json:"count"`
	Meaning string `json:"meaning"`
}

type CountRowOut struct {
	Name  string `json:"name"`
	Code  string `json:"code,omitempty"`
	Count int    `json:"count"`
}

type VariantArmOut struct {
	Name       string  `json:"name"`
	Unlabelled bool    `json:"unlabelled"`
	N          int     `json:"n"`
	Heard      int     `json:"heard"`
	Screening  int     `json:"screening"`
	Interview  int     `json:"interview"`
	Offer      int     `json:"offer"`
	Rejected   int     `json:"rejected"`
	Rate       float64 `json:"rate"`
	CILow      float64 `json:"ciLow"`
	CIHigh     float64 `json:"ciHigh"`
	Enough     bool    `json:"enough"`
}

type VariantCompareOut struct {
	Base    string  `json:"base"`
	Other   string  `json:"other"`
	DiffPct float64 `json:"diffPct"`
	LoPct   float64 `json:"loPct"`
	HiPct   float64 `json:"hiPct"`
	Tone    string  `json:"tone"`
	Verdict string  `json:"verdict"`
}

type VariantAppRowOut struct {
	JobID   int64  `json:"jobId"`
	Company string `json:"company"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Variant string `json:"variant"`
	Applied bool   `json:"applied"`
}

type ReqCountOut struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Jobs        int    `json:"jobs"`
	Required    int    `json:"required"`
	Preferred   int    `json:"preferred"`
	OwnerYes    int    `json:"ownerYes"`
	OwnerPartly int    `json:"ownerPartly"`
	OwnerNo     int    `json:"ownerNo"`
}

// OutcomeGroupOut counts what became of the applications that share one thing.
type OutcomeGroupOut struct {
	Dimension     string  `json:"dimension"` // Lead source, Role type or Fit score
	Label         string  `json:"label"`
	Sent          int     `json:"sent"`
	Replies       int     `json:"replies"`
	Interviews    int     `json:"interviews"`
	ReplyRate     float64 `json:"replyRate"` // 0 to 100
	InterviewRate float64 `json:"interviewRate"`
}

type JobAnalyticsOut struct {
	TotalLeads       int                 `json:"totalLeads"`
	OpenInTriage     int                 `json:"openInTriage"`
	Dismissed        int                 `json:"dismissed"`
	TrackedApps      int                 `json:"trackedApps"`
	AppliedCount     int                 `json:"appliedCount"`
	HeardBackCount   int                 `json:"heardBackCount"`
	ScreeningCount   int                 `json:"screeningCount"`
	InterviewCount   int                 `json:"interviewCount"`
	OfferCount       int                 `json:"offerCount"`
	RejectedCount    int                 `json:"rejectedCount"`
	WithdrawnCount   int                 `json:"withdrawnCount"`
	ResponseRate     float64             `json:"responseRate"`
	ResponseCILow    float64             `json:"responseCiLow"`
	ResponseCIHigh   float64             `json:"responseCiHigh"`
	ResponseNote     string              `json:"responseNote"`
	Funnel           []FunnelStepOut     `json:"funnel"`
	Weekly           []WeeklyPointOut    `json:"weekly"`
	ScoreBands       []ScoreBandOut      `json:"scoreBands"`
	Markets          []CountRowOut       `json:"markets"`
	Arrangements     []CountRowOut       `json:"arrangements"`
	ListingAges      []CountRowOut       `json:"listingAges"`
	VariantArms      []VariantArmOut     `json:"variantArms"`
	VariantCompares  []VariantCompareOut `json:"variantCompares"`
	VariantApps      []VariantAppRowOut  `json:"variantApps"`
	LeadsProfiled    int                 `json:"leadsProfiled"`
	CompaniesTotal   int                 `json:"companiesTotal"`
	CompaniesWithHQ  int                 `json:"companiesWithHq"`
	HomeState        string              `json:"homeState,omitempty"`
	HQByState        []CountRowOut       `json:"hqByState"`
	HQByCountry      []CountRowOut       `json:"hqByCountry"`
	HQCities         []CountRowOut       `json:"hqCities"`
	OpenByState      []CountRowOut       `json:"openByState"`
	OpenNationwide   int                 `json:"openNationwide"`
	RemoteReach      []CountRowOut       `json:"remoteReach"`
	OfficeCities     []CountRowOut       `json:"officeCities"`
	CompanySizes     []CountRowOut       `json:"companySizes"`
	CompanyOwnership []CountRowOut       `json:"companyOwnership"`
	TopRequirements  []ReqCountOut       `json:"topRequirements"`
	ProfileGaps      []ReqCountOut       `json:"profileGaps"`
	OutcomeGroups    []OutcomeGroupOut   `json:"outcomeGroups"`
}

// --- Report DTOs ---

// JobReportOut is every number of the job search, and the same as text. The
// fields mean what they do in jobs.SearchReport.
type JobReportOut struct {
	GeneratedAt    string               `json:"generatedAt"`
	Analytics      JobAnalyticsOut      `json:"analytics"`
	Stages         []CountRowOut        `json:"stages"`
	ActivePipeline int                  `json:"activePipeline"`
	Scores         JobReportScoresOut   `json:"scores"`
	Pay            JobReportPayOut      `json:"pay"`
	Workflow       JobReportWorkflowOut `json:"workflow"`
	Activity       JobReportActivityOut `json:"activity"`
	Markdown       string               `json:"markdown"`
}

type JobReportScoresOut struct {
	SavedCount    int     `json:"savedCount"`
	SavedAvg      float64 `json:"savedAvg"`
	SavedMedian   float64 `json:"savedMedian"`
	AppliedCount  int     `json:"appliedCount"`
	AppliedAvg    float64 `json:"appliedAvg"`
	AppliedMedian float64 `json:"appliedMedian"`
	Strong80Plus  int     `json:"strong80Plus"`
	Fair60To79    int     `json:"fair60To79"`
	WeakBelow60   int     `json:"weakBelow60"`
	Unscored      int     `json:"unscored"`
}

type JobReportPayOut struct {
	SavedWithPay   int `json:"savedWithPay"`
	SavedMin       int `json:"savedMin"`
	SavedMedian    int `json:"savedMedian"`
	SavedP75       int `json:"savedP75"`
	SavedMax       int `json:"savedMax"`
	AppliedWithPay int `json:"appliedWithPay"`
	AppliedMedian  int `json:"appliedMedian"`
	AppliedMax     int `json:"appliedMax"`
}

type JobReportWorkflowOut struct {
	OpenTodayActions    int `json:"openTodayActions"`
	OverdueFollowUps    int `json:"overdueFollowUps"`
	DueThisWeek         int `json:"dueThisWeek"`
	UpcomingInterviews  int `json:"upcomingInterviews"`
	DeadlinesSoon       int `json:"deadlinesSoon"`
	DeadlinesPassed     int `json:"deadlinesPassed"`
	ReadyToApply        int `json:"readyToApply"`
	NeedsAnswers        int `json:"needsAnswers"`
	Blocked             int `json:"blocked"`
	DuplicateFormGroups int `json:"duplicateFormGroups"`
	UnansweredQuestions int `json:"unansweredQuestions"`
	MissingLogs         int `json:"missingLogs"`
}

type JobReportActivityOut struct {
	Companies              int           `json:"companies"`
	Requirements           int           `json:"requirements"`
	TailoredResumes        int           `json:"tailoredResumes"`
	CoverLetters           int           `json:"coverLetters"`
	Submissions            int           `json:"submissions"`
	SubmittedFiles         int           `json:"submittedFiles"`
	Communications         int           `json:"communications"`
	EmployerMessagesTotal  int           `json:"employerMessagesTotal"`
	EmployerMessagesByKind []CountRowOut `json:"employerMessagesByKind"`
	InterviewsTotal        int           `json:"interviewsTotal"`
	ApplicationLogs        int           `json:"applicationLogs"`
	SavedSearches          int           `json:"savedSearches"`
	WatchedListings        int           `json:"watchedListings"`
	ResearchPending        int           `json:"researchPending"`
	ResearchClaimed        int           `json:"researchClaimed"`
	ResearchChecked        int           `json:"researchChecked"`
	WeeklyAvg4W            float64       `json:"weeklyAvg4w"`
	WeeklyPeak             int           `json:"weeklyPeak"`
	MCPCallsTotal          int           `json:"mcpCallsTotal"`
}

// --- Data & MCP DTOs ---

type MCPAuditOut struct {
	ID          int64  `json:"id"`
	At          string `json:"at"`
	TokenPrefix string `json:"tokenPrefix"`
	Tool        string `json:"tool"`
	OK          bool   `json:"ok"`
	DurationMs  int64  `json:"durationMs"`
	Summary     string `json:"summary"`
}

type JobDataSummaryOut struct {
	Jobs           int           `json:"jobs"`
	Applications   int           `json:"applications"`
	Documents      int           `json:"documents"`
	Communications int           `json:"communications"`
	Interviews     int           `json:"interviews"`
	Companies      int           `json:"companies"`
	Requirements   int           `json:"requirements"`
	Submissions    int           `json:"submissions"`
	DBBytes        int64         `json:"dbBytes"`
	MCPAudit       []MCPAuditOut `json:"mcpAudit"`
}

// --- Workbench (Employer Searches & Research Queue) DTOs ---

type WatchedListingOut struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	Location  string `json:"location"`
	Remote    bool   `json:"remote"`
	Published string `json:"published"`
	Repost    bool   `json:"repost"`
	Level     string `json:"level,omitempty"` // 1, 2 or 3 when the title says so
	JobID     int64  `json:"jobId,omitempty"`
}

type EmployerSearchOut struct {
	ID          int64               `json:"id"`
	Name        string              `json:"name"`
	Company     string              `json:"company"`
	Provider    string              `json:"provider"`
	Slug        string              `json:"slug"`
	Keywords    string              `json:"keywords"`
	Location    string              `json:"location"`
	Levels      string              `json:"levels"` // any of the digits 1, 2 and 3; "" for every level
	BoardURL    string              `json:"boardUrl"`
	Remote      bool                `json:"remote"`
	Days        int                 `json:"days"`
	LastChecked string              `json:"lastChecked"`
	LastError   string              `json:"lastError"`
	Matches     []WatchedListingOut `json:"matches"`
}

type ResearchTaskOut struct {
	ID       int64  `json:"id"`
	Batch    string `json:"batch"`
	Target   string `json:"target"`
	Owner    string `json:"owner"`
	State    string `json:"state"`
	Summary  string `json:"summary"`
	Leads    string `json:"leads"`
	Finished string `json:"finished"`
}

type JobWorkbenchOut struct {
	Searches []EmployerSearchOut `json:"searches"`
	Tasks    []ResearchTaskOut   `json:"tasks"`
}

type EmployerSearchIn struct {
	ID       int64  `json:"id,omitempty"`
	Name     string `json:"name"`
	Company  string `json:"company"`
	BoardURL string `json:"boardUrl"`
	Keywords string `json:"keywords"`
	Location string `json:"location"`
	Levels   string `json:"levels,omitempty"` // "", or any of 1, 2 and 3: "23" or "2,3"
	Remote   bool   `json:"remote"`
	Days     int    `json:"days"` // 0 to 365; 0 shows every age
}

type SearchTrackIn struct {
	SearchID  int64 `json:"searchId"`
	ListingID int64 `json:"listingId"`
}

type ResearchEnqueueIn struct {
	Batch   string   `json:"batch"`
	Targets []string `json:"targets"`
}

// --- Today DTOs ---

type JobsTodayIn struct {
	IncludeDone bool   `json:"includeDone,omitempty"` // also the done and snoozed items
	Kind        string `json:"kind,omitempty"`        // invite, interview, deadline or follow; "" for all
	Limit       int    `json:"limit,omitempty"`       // how many items to send, jobsTodayFirst if 0
	Offset      int    `json:"offset,omitempty"`
}

type TodayItemOut struct {
	ActionKey    string `json:"actionKey"`
	Kind         string `json:"kind"`     // invite, interview, deadline or follow
	Priority     int    `json:"priority"` // 0 comes first
	JobID        int64  `json:"jobId"`
	Company      string `json:"company"`
	Title        string `json:"title"`
	Status       string `json:"status"`
	Summary      string `json:"summary"`
	Detail       string `json:"detail,omitempty"`
	DueDate      string `json:"dueDate"` // YYYY-MM-DD, or YYYY-MM-DDTHH:MM for an interview
	Done         bool   `json:"done"`
	SnoozedUntil string `json:"snoozedUntil,omitempty"` // set only while the snooze runs
	URL          string `json:"url,omitempty"`          // the posting, if its address is safe to link to
}

// JobsTodayOut is a part of the day's list: kind by kind, the open items of each
// first. The counts cover every item, of every kind, however few Items has; a
// snoozed item is neither open nor done.
type JobsTodayOut struct {
	Items     []TodayItemOut `json:"items"`
	OpenCount int            `json:"openCount"`
	DoneCount int            `json:"doneCount"`
	Snoozed   int            `json:"snoozed,omitempty"`
	OpenOf    map[string]int `json:"openOf,omitempty"` // the open ones by kind
	Total     int            `json:"total"`            // how many items the question matches
}

type TodayActionIn struct {
	ActionKey   string `json:"actionKey"`
	Action      string `json:"action"`                // done, snooze or reopen
	SnoozeUntil string `json:"snoozeUntil,omitempty"` // a future YYYY-MM-DD, for snooze
}

// --- Workflow DTOs ---

type JobsWorkflowIn struct {
	LogQuery string `json:"logQuery,omitempty"`
	LogSort  string `json:"logSort,omitempty"`  // "" or applied, missing, recent, company
	MailKind string `json:"mailKind,omitempty"` // "" or all, Receipt, Recruiter reply, Interview, Rejection
	Rows     int    `json:"rows,omitempty"`     // how much of each long list to send, 100 if 0
}

// JobsPickIn asks for the jobs a picker suggests while someone types.
type JobsPickIn struct {
	Q       string `json:"q,omitempty"`       // words of the company and the title, or a job's number
	Company string `json:"company,omitempty"` // only this employer's jobs
}

type JobsPickOut struct {
	Jobs []LinkedJobOut `json:"jobs"` // those in progress first, then the last changed
	More bool           `json:"more"` // others match too
}

type LinkedJobOut struct {
	JobID   int64  `json:"jobId"`
	Company string `json:"company"`
	Title   string `json:"title"`
	Status  string `json:"status,omitempty"`
}

type ReadinessItemOut struct {
	JobID           int64    `json:"jobId"`
	Company         string   `json:"company"`
	Title           string   `json:"title"`
	Status          string   `json:"status"`
	Priority        string   `json:"priority,omitempty"`
	HasScore        bool     `json:"hasScore"`
	Score           int      `json:"score"`
	Deadline        string   `json:"deadline,omitempty"`
	FormURL         string   `json:"formUrl"` // the employer's form, or else the posting
	State           string   `json:"state"`   // ready, needs_answers or blocked
	Reasons         []string `json:"reasons,omitempty"`
	Blocks          []string `json:"blocks,omitempty"` // the kind of the first Reasons: closed, deadline, verify, duplicate or action
	OpenQuestions   []string `json:"openQuestions,omitempty"`
	AnswersComplete bool     `json:"answersComplete"`
	DuplicateJobIDs []int64  `json:"duplicateJobIds,omitempty"`
	RecordedForm    string   `json:"recordedForm,omitempty"`
}

// DuplicateFormOut is a set of jobs that lead to the same employer form.
type DuplicateFormOut struct {
	FormURL string         `json:"formUrl"`
	Jobs    []LinkedJobOut `json:"jobs"`
}

// ReadinessCountsOut is how many there are of each, however many are sent.
type ReadinessCountsOut struct {
	Ready          int `json:"ready"`
	NeedsAnswers   int `json:"needsAnswers"`
	Blocked        int `json:"blocked"`
	DuplicateForms int `json:"duplicateForms"`
}

type ReadinessOut struct {
	Total          int                `json:"total"`
	Counts         ReadinessCountsOut `json:"counts"`
	Ready          []ReadinessItemOut `json:"ready"`
	NeedsAnswers   []ReadinessItemOut `json:"needsAnswers"`
	Blocked        []ReadinessItemOut `json:"blocked"`
	DuplicateForms []DuplicateFormOut `json:"duplicateForms"`
}

type ScreeningQuestionBankOut struct {
	ID         int64          `json:"id"`
	Scope      string         `json:"scope"` // "" for any employer, or one employer's name in lower case
	Prompt     string         `json:"prompt"`
	Answer     string         `json:"answer"` // "" while unanswered
	JobCount   int            `json:"jobCount"`
	LinkedJobs []LinkedJobOut `json:"linkedJobs"` // the first 50
}

type EmployerMessageOut struct {
	MessageKey string `json:"messageKey"`
	JobID      int64  `json:"jobId"`
	Company    string `json:"company"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	Received   string `json:"received"`
	Kind       string `json:"kind"`
	FollowUp   string `json:"followUp"` // when the employer said a reply would come
}

type ApplicationLogOut struct {
	JobID          int64  `json:"jobId"`
	Company        string `json:"company"`
	Title          string `json:"title"`
	Status         string `json:"status"`
	AppliedDate    string `json:"appliedDate"`
	Missing        bool   `json:"missing"` // no log yet
	CompanySummary string `json:"companySummary"`
	JobSummary     string `json:"jobSummary"`
	FitNotes       string `json:"fitNotes"`
	Notes          string `json:"notes"`
	Sources        string `json:"sources"`
	UpdatedAt      string `json:"updatedAt"`
}

type JobsWorkflowOut struct {
	Readiness ReadinessOut               `json:"readiness"`
	Questions []ScreeningQuestionBankOut `json:"questions"` // unanswered first
	Messages  []EmployerMessageOut       `json:"messages"`  // newest first
	Logs      []ApplicationLogOut        `json:"logs"`
	LogCount  int                        `json:"logCount"`  // the logs that match, however many are sent
	LogsUnset int                        `json:"logsUnset"` // of those, the applications without a log
	Jobs      []LinkedJobOut             `json:"jobs"`      // what a picker offers before anything is typed; JobsPick finds the rest
	Twins     []LinkedJobOut             `json:"twins"`     // the jobs that DuplicateJobIDs point to
}

// SaveScreeningAnswerIn names a question by its ID, or by its wording and scope
// when QuestionID is 0. New wording adds a question.
type SaveScreeningAnswerIn struct {
	QuestionID int64  `json:"questionId,omitempty"`
	Prompt     string `json:"prompt,omitempty"`
	Scope      string `json:"scope,omitempty"` // "" or general for any employer, or one employer's name
	Answer     string `json:"answer"`          // "" marks it unanswered
}

type LinkScreeningQuestionIn struct {
	JobID  int64  `json:"jobId"`
	Prompt string `json:"prompt"`
	Scope  string `json:"scope"` // employer or general
}

type ImportEmployerMailIn struct {
	JobID      int64  `json:"jobId"`
	MessageKey string `json:"messageKey"` // the email's own ID; the same one is recorded once
	Received   string `json:"received"`   // YYYY-MM-DD
	Kind       string `json:"kind"`       // Receipt, Recruiter reply, Interview or Rejection
	FollowUp   string `json:"followUp,omitempty"`
}

type JobCompleteAnswersIn struct {
	JobID    int64 `json:"jobId"`
	Complete bool  `json:"complete"`
}
