package contests

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"acmmanager/server/internal/platform"
)

const (
	maxFileBytes = 5 << 20
	maxRows      = 20_000
	previewLimit = 100
)

var columns = map[string][]string{
	"results": {"entry_key", "member_code", "rank_no", "solved", "score", "penalty_minutes"},
	"cells":   {"entry_key", "label", "outcome", "score", "wrong_before_ac", "first_ac_seconds"},
	"tasks":   {"task_id", "member_code", "decision", "evidence_ref"},
}

type Preview struct {
	Notice      string       `json:"notice,omitempty"`
	BatchID     string       `json:"batchId"`
	ETag        string       `json:"etag"`
	Phase       string       `json:"phase"`
	Added       int          `json:"added"`
	Changed     int          `json:"changed"`
	Unchanged   int          `json:"unchanged"`
	Changes     []Change     `json:"changes"`
	Issues      []Issue      `json:"issues"`
	Headers     []string     `json:"headers"`
	Rows        []PreviewRow `json:"rows"`
	CellHeaders []string     `json:"cellHeaders,omitempty"`
	CellRows    []PreviewRow `json:"cellRows,omitempty"`
}

type Change struct {
	Row    int     `json:"row"`
	Field  string  `json:"field"`
	Before *string `json:"before"`
	After  *string `json:"after"`
}
type Issue struct {
	Row    int    `json:"row"`
	Field  string `json:"field"`
	Reason string `json:"reason"`
}
type PreviewRow struct {
	Row    int      `json:"row"`
	Values []string `json:"values"`
}

// A staged batch only keeps canonical values needed for revalidation. It is
// removed on commit. Unmatched remote entrants never appear in these rows.
type sourceData struct {
	Kind      string       `json:"kind"`
	ContestID int64        `json:"contestId"`
	Rows      []PreviewRow `json:"rows"`
	Cells     []PreviewRow `json:"cells,omitempty"` // Optional second sheet on OJ imports.
	// Only complete, unfiltered API standings can supersede one another.
	CompleteKey string `json:"completeKey,omitempty"`
	CacheKey    string `json:"cacheKey,omitempty"`
}

func (d sourceData) scope() string {
	if d.Kind == "tasks" {
		return "tasks"
	}
	return d.Kind + ":" + idString(d.ContestID)
}

func (d sourceData) preview() Preview {
	p := Preview{
		Changes: []Change{}, Issues: []Issue{}, Headers: columns[d.Kind],
		Rows: d.Rows[:min(len(d.Rows), previewLimit)],
	}
	if len(d.Cells) > 0 {
		p.CellHeaders = columns["cells"]
		p.CellRows = d.Cells[:min(len(d.Cells), previewLimit)]
	}
	return p
}

type upload struct {
	platform string
	scope    string
	kind     string
	data     []byte
}

func uploadError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return &ValidationError{413, "TOO_LARGE", "CSV 文件不能超过 5 MiB"}
	}
	return &ValidationError{400, "INVALID_FORM", "请上传完整的 CSV 文件和导入参数"}
}

// Stream parts explicitly instead of spilling authenticated data to disk.
func readUpload(w http.ResponseWriter, r *http.Request, registry *platform.Registry) (upload, error) {
	var u upload
	r.Body = http.MaxBytesReader(w, r.Body, maxFileBytes+(1<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		return u, uploadError(err)
	}
	seen := map[string]bool{}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return u, uploadError(err)
		}
		name := part.FormName()
		if seen[name] {
			return u, invalid("导入参数或文件重复")
		}
		seen[name] = true
		if name == "file" {
			if !strings.HasSuffix(strings.ToLower(part.FileName()), ".csv") {
				return u, invalid("只接受 CSV 文件")
			}
			u.data, err = io.ReadAll(io.LimitReader(part, maxFileBytes+1))
			if err != nil {
				return u, uploadError(err)
			}
			if len(u.data) > maxFileBytes {
				return u, &ValidationError{413, "TOO_LARGE", "CSV 文件不能超过 5 MiB"}
			}
			continue
		}
		if part.FileName() != "" {
			return u, invalid("只能上传一个 CSV 文件")
		}
		raw, err := io.ReadAll(io.LimitReader(part, 257))
		if err != nil {
			return u, uploadError(err)
		}
		value := strings.TrimSpace(string(raw))
		if len(raw) > 256 || !utf8.Valid(raw) || !validText(value, 160) {
			return u, invalid("导入参数不正确")
		}
		switch name {
		case "platform":
			u.platform = value
		case "scopeKey":
			u.scope = value
		case "kind":
			u.kind = value
		default:
			return u, invalid("不支持的导入参数")
		}
	}
	if len(u.data) == 0 || u.scope == "" || u.kind == "" || u.platform == "" {
		return u, invalid("请选择平台、数据类型、导入范围和 CSV 文件")
	}
	if err := registry.CheckImport(u.platform, platform.ImportKind(u.kind)); err != nil {
		if errors.Is(err, platform.ErrUnknown) {
			return u, &ValidationError{422, "PLATFORM_UNAVAILABLE", "平台未启用"}
		}
		return u, &ValidationError{422, "CAPABILITY_UNSUPPORTED", "该平台不支持此导入类型"}
	}
	if u.kind == "tasks" && u.scope != "tasks" {
		return u, invalid("任务凭证请使用 tasks 范围")
	}
	return u, nil
}

func parseCSV(b []byte, kind string) ([]PreviewRow, error) {
	header, ok := columns[kind]
	if !ok {
		return nil, invalid("不支持的成绩类型")
	}
	if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil, invalid("请保存为 UTF-8 编码的 CSV 文件")
	}
	c := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})))
	c.FieldsPerRecord = len(header)
	row, err := c.Read()
	for i := range row {
		row[i] = strings.TrimSpace(row[i])
	}
	if err != nil || !slices.Equal(row, header) {
		return nil, invalid("CSV 表头应为 " + strings.Join(header, ","))
	}
	rows := make([]PreviewRow, 0)
	for {
		values, err := c.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				return nil, invalid(fmt.Sprintf("CSV 第 %d 行的列数或引号格式不正确", pe.StartLine))
			}
			return nil, invalid("CSV 格式错误")
		}
		if len(rows) >= maxRows {
			return nil, invalid("单次最多导入 20000 行")
		}
		line, _ := c.FieldPos(0)
		for i, v := range values {
			if strings.IndexFunc(v, unicode.IsControl) >= 0 {
				return nil, invalid(fmt.Sprintf("CSV 第 %d 行含换行或控制字符", line))
			}
			values[i] = strings.TrimSpace(v)
			if len(values[i]) > 2000 {
				return nil, invalid(fmt.Sprintf("CSV 第 %d 行的字段过长", line))
			}
		}
		rows = append(rows, PreviewRow{Row: line, Values: values})
	}
	if len(rows) == 0 {
		return nil, invalid("CSV 中没有数据行")
	}
	return rows, nil
}
