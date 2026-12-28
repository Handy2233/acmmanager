package ingestion

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"acmmanager/server/internal/platform"
)

// PracticeFile keeps the first occurrence of each normalized submission ID.
type PracticeFile struct {
	Rows       int // input records, including identical repeats
	Duplicates int // additional copies removed from Records
	Records    []PracticeRecord
}

// PracticeRecord carries the platform UID, not a local roster assignment.
type PracticeRecord struct {
	UID        string
	Submission platform.Submission
	Line       int // physical source line, with the header at line 1
}

const (
	maxPracticeBytes = 2 << 20
	maxPracticeRows  = 10_000
	maxPracticeName  = 160
)

var (
	practiceColumns = []string{"uid", "submission_id", "problem_id", "submitted_at", "verdict", "mode", "problem_name"}
	practicePID     = regexp.MustCompile(`^(?:(?:[PBTU]|AT|SP|UVA)[1-9][0-9]{0,9}|CF[1-9][0-9]{0,9}[A-Z][0-9]{0,2}|AT_[A-Z0-9]+(?:_[A-Z0-9]+)+)$`)
	practiceRFC3339 = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{1,6})?(?:Z|[+-](?:[01][0-9]|2[0-3]):[0-5][0-9])$`)
	practiceZone    = time.FixedZone("Asia/Shanghai", 8*3600)
)

// ParsePracticeCSV validates an authorized file without looking up members,
// publishing results or asserting that the file covers an entire time range.
// Errors are safe to present to the uploader and contain no source values.
func ParsePracticeCSV(raw string, now time.Time) (PracticeFile, error) {
	var empty, out PracticeFile
	if len(raw) > maxPracticeBytes {
		return empty, errors.New("提交记录文件不能超过 2 MiB")
	}
	raw = strings.TrimPrefix(raw, "\uFEFF")
	// Bound field allocations before encoding/csv sees a malformed row with
	// millions of delimiters. Only the optional title can contain commas.
	line := 0
	for text := range strings.SplitSeq(strings.TrimSuffix(raw, "\n"), "\n") {
		line++
		if line > maxPracticeRows+1 {
			return empty, fmt.Errorf("第 %d 行超出每批 10000 条记录的上限", line)
		}
		if !utf8.ValidString(text) || strings.ContainsRune(text, utf8.RuneError) {
			return empty, fmt.Errorf("第 %d 行不是有效的 UTF-8 文本", line)
		}
		if strings.Count(text, ",") > len(practiceColumns)-1+maxPracticeName {
			return empty, fmt.Errorf("第 %d 行分隔符过多，请检查列数或题名", line)
		}
		if strings.Count(text, `"`)%2 != 0 {
			return empty, fmt.Errorf("第 %d 行的引号未配对或包含换行", line)
		}
	}
	r := csv.NewReader(strings.NewReader(raw))
	r.ReuseRecord = true
	header, err := r.Read()
	if err != nil || (len(header) != 6 && len(header) != 7) || !slices.Equal(header, practiceColumns[:len(header)]) {
		return empty, errors.New("第 1 行的表头或列顺序不正确，请使用训练提交模板")
	}
	if first, _ := r.FieldPos(0); first != 1 {
		return empty, errors.New("第 1 行应为训练提交表头")
	}
	seen := make(map[string]int)
	for {
		fields, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			var parse *csv.ParseError
			if errors.As(err, &parse) {
				return empty, fmt.Errorf("第 %d 行的列数或引号格式不正确", parse.StartLine)
			}
			return empty, errors.New("无法读取训练提交文件")
		}
		line, _ := r.FieldPos(0)
		record, err := practiceRow(fields, line, now)
		if err != nil {
			return empty, err
		}
		out.Rows++
		key := record.Submission.ExternalID
		if i, ok := seen[key]; ok {
			first := out.Records[i]
			if first.UID != record.UID || !reflect.DeepEqual(first.Submission, record.Submission) {
				return empty, fmt.Errorf("第 %d 行与第 %d 行提交编号相同但内容不一致", line, first.Line)
			}
			out.Duplicates++
			continue
		}
		seen[key] = len(out.Records)
		out.Records = append(out.Records, record)
	}
	if out.Rows == 0 {
		return empty, errors.New("第 1 行表头后没有训练提交记录")
	}
	return out, nil
}

func practiceRow(fields []string, line int, now time.Time) (PracticeRecord, error) {
	var empty PracticeRecord
	for i, v := range fields {
		if strings.IndexFunc(v, unicode.IsControl) >= 0 || strings.ContainsAny(v, "\u2028\u2029\uFEFF") {
			return empty, fmt.Errorf("第 %d 行包含换行或控制字符", line)
		}
		fields[i] = strings.TrimSpace(v)
	}
	uid := practiceID(fields[0])
	if uid == "" || len(uid) > 12 {
		return empty, fmt.Errorf("第 %d 行的洛谷账号编号须为不超过 12 位的正整数", line)
	}
	item := platform.Submission{ExternalID: practiceID(fields[1])}
	if item.ExternalID == "" {
		return empty, fmt.Errorf("第 %d 行的提交编号须为有效的正整数", line)
	}
	// Validate the alphabet before case folding to avoid turning Unicode
	// lookalikes into another problem's ASCII identifier.
	if len(fields[2]) > 100 || len(fields[2]) != utf8.RuneCountInString(fields[2]) {
		return empty, fmt.Errorf("第 %d 行的题号格式不正确，请填写洛谷题号", line)
	}
	item.ProblemKey = strings.ToUpper(fields[2])
	if !practicePID.MatchString(item.ProblemKey) {
		return empty, fmt.Errorf("第 %d 行的题号格式不正确，请填写洛谷题号", line)
	}
	at, ok := practiceTime(fields[3], now)
	if !ok {
		return empty, fmt.Errorf("第 %d 行的提交时间无效，请填写真实的北京时间或带时区的时间", line)
	}
	item.SubmittedAt = at
	item.Verdict = practiceVerdict(fields[4])
	if item.Verdict == "" {
		return empty, fmt.Errorf("第 %d 行的评测结果无法识别", line)
	}
	item.Final = item.Verdict != "PENDING" && item.Verdict != "UKE"
	item.Mode = fields[5]
	switch item.Mode {
	case "practice", "contest", "virtual", "unofficial":
	default:
		return empty, fmt.Errorf("第 %d 行的训练模式无效", line)
	}
	if len(fields) == 7 {
		item.ProblemName = fields[6]
		if utf8.RuneCountInString(item.ProblemName) > maxPracticeName {
			return empty, fmt.Errorf("第 %d 行的题名不能超过 160 个字符", line)
		}
	}
	return PracticeRecord{UID: uid, Submission: item, Line: line}, nil
}

// Require decimal digits only. Never accept a float, sign or spreadsheet's
// scientific notation for a submission identity.
func practiceID(s string) string {
	s = strings.TrimLeft(s, "0")
	if len(s) == 0 || len(s) > 19 || strings.Trim(s, "0123456789") != "" {
		return ""
	}
	if _, err := strconv.ParseInt(s, 10, 64); err != nil {
		return ""
	}
	return s
}

func practiceTime(s string, now time.Time) (time.Time, bool) {
	var t time.Time
	var err error
	switch {
	case len(s) == len(time.DateTime):
		t, err = time.ParseInLocation(time.DateTime, s, practiceZone)
	case practiceRFC3339.MatchString(s):
		// PostgreSQL timestamps persist microseconds. Reject excess precision
		// instead of silently conflating two distinct recorded instants.
		t, err = time.Parse(time.RFC3339, s)
	default:
		return time.Time{}, false
	}
	// Reject placeholder dates, including Unix epoch and zero time.
	if err != nil || t.In(practiceZone).Year() < 2000 || t.After(now) {
		return time.Time{}, false
	}
	return t.UTC(), true
}

func practiceVerdict(raw string) string {
	switch strings.ToUpper(raw) {
	case "AC", "ACCEPT", "ACCEPTED", "通过", "程序通过":
		return "AC"
	case "WA", "WRONG ANSWER", "答案错误", "错误答案":
		return "WA"
	case "TLE", "TIME LIMIT EXCEEDED", "超时", "超出时间限制", "时间超限":
		return "TLE"
	case "MLE", "MEMORY LIMIT EXCEEDED", "超出内存限制", "内存超限":
		return "MLE"
	case "RE", "RUNTIME ERROR", "RUN TIME ERROR", "运行时错误", "运行错误":
		return "RE"
	case "CE", "COMPILE ERROR", "COMPILATION ERROR", "编译错误", "编译失败":
		return "CE"
	case "OLE", "OUTPUT LIMIT EXCEEDED", "输出超过限制", "输出超限":
		return "OLE"
	case "PE", "PRESENTATION ERROR", "格式错误", "输出格式错误":
		return "PE"
	case "PARTIAL", "PC", "PARTIALLY CORRECT", "部分正确", "部分通过":
		return "PARTIAL"
	case "PENDING", "WAITING", "JUDGING", "等待评测", "评测中", "待判":
		return "PENDING"
	case "UKE", "UNKNOWN ERROR", "出现未知错误", "未知错误":
		return "UKE"
	}
	return ""
}
