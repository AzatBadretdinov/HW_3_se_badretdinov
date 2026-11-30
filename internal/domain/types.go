package domain

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxArtifactBytes = 10 << 20
const MaxUploadBytes = MaxArtifactBytes + (64 << 10)

const (
	Passed  = "passed"
	Failed  = "failed"
	Pending = "pending"
)

var submissionID = regexp.MustCompile("^[a-f0-9]{32}$")
var assignmentID = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}._-]{0,63}$`)

type Submission struct {
	ID           string    `json:"id"`
	Student      string    `json:"student"`
	AssignmentID string    `json:"assignment_id"`
	SubmittedAt  time.Time `json:"submitted_at"`
	Filename     string    `json:"filename"`
	SizeBytes    int64     `json:"size_bytes"`
}

type Report struct {
	SubmissionID string    `json:"submission_id"`
	AssignmentID string    `json:"assignment_id"`
	CheckedAt    time.Time `json:"checked_at"`
	Status       string    `json:"status"`
	Success      bool      `json:"success"`
	Details      []string  `json:"details"`
}

type Result struct {
	Submission Submission `json:"submission"`
	Status     string     `json:"status"`
	Report     *Report    `json:"report"`
}

type Summary struct {
	AssignmentID string   `json:"assignment_id"`
	Total        int      `json:"total"`
	Passed       int      `json:"passed"`
	Failed       int      `json:"failed"`
	Pending      int      `json:"pending"`
	Items        []Result `json:"items"`
}

func NewSubmissionID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes[:]), nil
}

func ValidSubmissionID(id string) bool {
	return submissionID.MatchString(id)
}

func ValidAssignmentID(id string) bool {
	return utf8.ValidString(id) && assignmentID.MatchString(id)
}

func ValidText(value string, max int) bool {
	return utf8.ValidString(value) && value != "" && utf8.RuneCountInString(value) <= max &&
		strings.IndexFunc(value, unicode.IsControl) == -1
}
