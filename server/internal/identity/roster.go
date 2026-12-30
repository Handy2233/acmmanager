package identity

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"acmmanager/server/internal/httpx"
)

const maxRosterRows = 100

type rosterRow struct {
	Line        int               `json:"line"`
	Code        string            `json:"code"`
	DisplayName string            `json:"displayName"`
	Accounts    map[string]string `json:"accounts"`
	Issues      []string          `json:"issues"`
}

type rosterPreview struct {
	ETag string      `json:"etag"`
	Rows []rosterRow `json:"rows"`
}

type initialLogin struct {
	ID              int64  `json:"id,string"`
	Code            string `json:"code"`
	DisplayName     string `json:"displayName"`
	InitialPassword string `json:"initialPassword"`
	hash            string
}

type rosterInputError string

func (e rosterInputError) Error() string { return string(e) }

var errRosterChanged = errors.New("roster preview is out of date")

// Platform columns come from the same registry as single-account binding.
// Identity and password fields are deliberately not accepted from the file.
func (s *service) parseRoster(input string) ([]rosterRow, error) {
	if len(input) > 512<<10 {
		return nil, rosterInputError("名册不能超过 512 KiB")
	}
	if !utf8.ValidString(input) || strings.ContainsAny(input, "\x00\uFFFD") {
		return nil, rosterInputError("请使用 UTF-8 编码的 CSV 名册")
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(input, "\uFEFF")))
	header, err := r.Read()
	if err != nil {
		return nil, rosterInputError("请提供含表头的 CSV 名册")
	}
	allowed := map[string]bool{"code": true, "display_name": true}
	for _, p := range s.registry.List() {
		if p.BindAccount {
			allowed[p.Code] = true
		}
	}
	columns := map[string]int{}
	for i, v := range header {
		key := strings.TrimSpace(v)
		if !allowed[key] {
			return nil, rosterInputError("表头只允许 code、display_name 和可绑定的平台编码，不接收密码或角色")
		}
		if _, ok := columns[key]; ok {
			return nil, rosterInputError("名册表头存在重复列")
		}
		columns[key] = i
		header[i] = key
	}
	for _, key := range []string{"code", "display_name"} {
		if _, ok := columns[key]; !ok {
			return nil, rosterInputError("请在表头中包含 code 和 display_name 两列")
		}
	}
	rows := []rosterRow{}
	first := make(map[[2]string]int)
	for {
		record, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var parse *csv.ParseError
			if errors.As(err, &parse) {
				return nil, rosterInputError(fmt.Sprintf("名册第 %d 行列数或引号格式错误", parse.StartLine))
			}
			return nil, rosterInputError("无法解析名册")
		}
		if len(rows) >= maxRosterRows {
			return nil, rosterInputError("每批最多导入 100 名队员")
		}
		line, _ := r.FieldPos(0)
		code, name := strings.TrimSpace(record[columns["code"]]), strings.TrimSpace(record[columns["display_name"]])
		row := rosterRow{Line: line, Code: code, DisplayName: name, Accounts: map[string]string{}, Issues: []string{}}
		checkDuplicate := func(namespace, value, what string) {
			k := [2]string{namespace, value}
			if prev, ok := first[k]; ok {
				msg := what + "在同一名册内重复"
				if !slices.Contains(rows[prev].Issues, msg) {
					rows[prev].Issues = append(rows[prev].Issues, msg)
				}
				row.Issues = append(row.Issues, fmt.Sprintf("%s与第 %d 行重复", what, rows[prev].Line))
			} else {
				first[k] = len(rows)
			}
		}
		if !validCode(code) {
			row.Issues = append(row.Issues, "队内编号格式不正确")
		} else {
			checkDuplicate("", code, "队内编号")
		}
		if !validName(name) {
			row.Issues = append(row.Issues, "姓名必填且不超过 48 字")
		}
		for i, col := range header {
			v := strings.TrimSpace(record[i])
			if v == "" || col == "code" || col == "display_name" {
				continue
			}
			key, err := s.registry.NormalizeAccount(col, v)
			if err != nil || key == "" || len(key) > 100 || strings.IndexFunc(key, unicode.IsControl) >= 0 {
				row.Issues = append(row.Issues, col+" 账号格式不正确")
				continue
			}
			checkDuplicate(col, key, col+" 账号")
			row.Accounts[col] = key
		}
		if len(row.Accounts) > 8 {
			row.Issues = append(row.Issues, "单名队员最多同时申请 8 个绑定")
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, rosterInputError("名册至少需要一名队员")
	}
	return rows, nil
}

type rosterDB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// Both the display pass and the write transaction check live identities.
// The unique constraints provide the final protection against concurrent imports.
func checkRoster(ctx context.Context, db rosterDB, rows []rosterRow) error {
	codes := make([]string, 0, len(rows))
	sources, keys := []string{}, []string{}
	for _, row := range rows {
		codes = append(codes, row.Code)
		for code, key := range row.Accounts {
			sources = append(sources, code)
			keys = append(keys, key)
		}
	}
	hits, err := db.Query(ctx, `SELECT '' AS platform,code FROM member WHERE code=ANY($1::text[])
        UNION ALL
        SELECT a.platform,a.external_key FROM oj_account a
        JOIN unnest($2::text[],$3::text[]) q(platform,key) ON a.platform=q.platform AND a.external_key=q.key
        WHERE a.disabled_at IS NULL`, codes, sources, keys)
	if err != nil {
		return err
	}
	defer hits.Close()
	used := map[[2]string]bool{}
	for hits.Next() {
		var pair [2]string
		if err := hits.Scan(&pair[0], &pair[1]); err != nil {
			return err
		}
		used[pair] = true
	}
	if err = hits.Err(); err != nil {
		return err
	}
	for i := range rows {
		row := &rows[i]
		if used[[2]string{"", row.Code}] {
			row.Issues = append(row.Issues, "队内编号已存在，请核对含归档成员的名册")
		}
		for code, key := range row.Accounts {
			if used[[2]string{code, key}] {
				row.Issues = append(row.Issues, code+" 账号已绑定或待核验")
			}
		}
		slices.Sort(row.Issues)
	}
	return nil
}

func (s *service) batchMembers(confirm bool) http.HandlerFunc {
	return httpx.RequireCoach(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var in struct {
			CSV string `json:"csv"`
		}
		if !httpx.Decode(w, r, &in) {
			return
		}
		actor := httpx.Actor(r)
		ctx := r.Context()
		rows, err := s.parseRoster(in.CSV)
		var input rosterInputError
		if errors.As(err, &input) {
			httpx.Error(w, r, 422, "INVALID_ROSTER", input.Error())
			return
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if err = checkRoster(ctx, s.pool, rows); err != nil {
			httpx.Internal(w, r, err)
			return
		}
		// The tag binds the review to this operator and the normalized rows,
		// including any conflicts. The source file is never persisted.
		data, err := json.Marshal([]any{"roster-v1", actor.ID, rows})
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		tag := fmt.Sprintf(`"%x"`, sha256.Sum256(data))
		if !confirm {
			w.Header().Set("ETag", tag)
			httpx.JSON(w, 200, rosterPreview{ETag: tag, Rows: rows})
			return
		}
		if r.Header.Get("If-Match") != tag {
			httpx.Error(w, r, 412, "STALE_PREVIEW", "请重新预览名册与账号冲突")
			return
		}
		if hasIssues(rows) {
			httpx.Error(w, r, 422, "INVALID_ROSTER", "请先修正所有异常行")
			return
		}
		if !s.reserve(w, r, "") {
			return
		}
		defer s.release()
		items, err := s.insertRoster(ctx, actor.ID, rows)
		var pg *pgconn.PgError
		switch {
		case errors.Is(err, errRosterChanged), errors.As(err, &pg) && (pg.Code == "23505" || pg.Code == "40P01"):
			httpx.Error(w, r, 412, "STALE_PREVIEW", "队内编号或平台账号已变化，请重新预览")
		case err != nil:
			failure(w, r, err)
		default:
			httpx.JSON(w, 201, map[string]any{"items": items})
		}
	})
}

func hasIssues(rows []rosterRow) bool {
	return slices.ContainsFunc(rows, func(row rosterRow) bool { return len(row.Issues) > 0 })
}

func (s *service) insertRoster(ctx context.Context, actorID int64, rows []rosterRow) ([]initialLogin, error) {
	// Do the costly password work under the shared hash budget and before
	// opening a database transaction. Plaintext exists only for this reply.
	items := make([]initialLogin, len(rows))
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		password := "M" + token()[:20]
		hash, err := hashPassword(password)
		if err != nil {
			return nil, err
		}
		items[i] = initialLogin{Code: row.Code, DisplayName: row.DisplayName, InitialPassword: password, hash: hash}
	}
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var active int64
		if err := tx.QueryRow(ctx, `SELECT id FROM member WHERE id=$1 AND role='coach' AND archived_at IS NULL
            AND NOT must_change_password FOR SHARE`, actorID).Scan(&active); err != nil {
			return err
		}
		if err := checkRoster(ctx, tx, rows); err != nil {
			return err
		}
		if hasIssues(rows) {
			return errRosterChanged
		}
		var ids []string
		n := 0
		for i, row := range rows {
			item := &items[i]
			if err := tx.QueryRow(ctx, `INSERT INTO member(code,display_name,role,password_hash,must_change_password)
                VALUES($1,$2,'member',$3,true) RETURNING id`, row.Code, row.DisplayName, item.hash).Scan(&item.ID); err != nil {
				return err
			}
			ids = append(ids, asText(item.ID))
			for code, key := range row.Accounts {
				if _, err := tx.Exec(ctx, `INSERT INTO oj_account(member_id,platform,external_key) VALUES ($1,$2,$3)`, item.ID, code, key); err != nil {
					return err
				}
				n++
			}
		}
		return httpx.Audit(ctx, tx, actorID, "member.batch", "roster:"+ids[0], map[string]any{"memberIds": ids, "accounts": n})
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}
