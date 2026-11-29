package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nex_drama/server/internal/domain/preflight"
)

// NewHandler constructs a Nex mcp-rules v1 compliant Streamable HTTP MCP server.
// Exposes mcp_list (R1/R4), projects_list, project_get, and clip_preflight tools.
func NewHandler(pool *pgxpool.Pool) http.Handler {
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "nex-drama",
		Version: "1.0.0",
	}, nil)

	type mcpListIn struct {
		Tool string `json:"tool,omitempty" jsonschema:"可选，仅返回指定工具的中文说明"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "mcp_list",
		Description: "读取 Nex Drama 项目 MCP 工具的中文参数、返回值、示例和副作用说明（遵循 Nex mcp-rules v1）。",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpListIn) (*mcp.CallToolResult, map[string]any, error) {
		all := []map[string]any{
			{
				"name":        "projects_list",
				"summary":     "列出云端短剧作品与核心制作进度",
				"description": "按更新时间倒序返回当前已创建的短剧作品列表及素材/片段通过计数，只读无副作用。",
				"readOnly":    true,
				"params":      []map[string]any{{"name": "status", "type": "string", "required": false, "description": "可选状态过滤：in_progress / completed / archived"}},
				"inputExample": map[string]any{"status": "in_progress"},
				"output": map[string]any{
					"fields":  []map[string]any{{"name": "projects", "type": "array", "description": "作品摘要列表"}},
					"example": map[string]any{"projects": []map[string]any{{"id": "00000000-0000-0000-0000-000000000001", "title": "示例短剧", "genre": "live-action", "ratio": "9:16"}}},
				},
			},
			{
				"name":        "project_get",
				"summary":     "读取单部作品的资产、分镜片段与待审状态",
				"description": "按作品 UUID 读取配置、资产、分镜片段与预算汇总，不包含任何模型密钥。",
				"readOnly":    true,
				"params":      []map[string]any{{"name": "projectId", "type": "string", "required": true, "description": "作品 UUID"}},
				"inputExample": map[string]any{"projectId": "00000000-0000-0000-0000-000000000001"},
				"output": map[string]any{
					"fields":  []map[string]any{{"name": "project", "type": "object", "description": "作品基础配置"}, {"name": "assets", "type": "array", "description": "资产列表"}, {"name": "clips", "type": "array", "description": "分镜片段列表"}},
					"example": map[string]any{"project": map[string]any{"title": "示例短剧"}, "assets": []any{}, "clips": []any{}},
				},
			},
			{
				"name":        "clip_preflight",
				"summary":     "运行 MiniMax H3 13 组离线预检与费用估算",
				"description": "对传入的视频提示词与参考素材执行 H3 执行前预检并编译标签，不调用任何付费接口。",
				"readOnly":    true,
				"params": []map[string]any{
					{"name": "promptText", "type": "string", "required": true, "description": "中文 H3 视频提示词正文"},
					{"name": "genre", "type": "string", "required": false, "description": "题材：3d-guoman / live-action / urban"},
					{"name": "durationSec", "type": "integer", "required": true, "description": "片段时长（4-15 秒）"},
					{"name": "resolution", "type": "string", "required": false, "description": "分辨率，默认 1080P（可选 480P/720P/1080P/2K/4K）"},
				},
				"inputExample": map[string]any{"promptText": "detailed_description: 0-6秒，镜头稳定推近，本镜头全程无人说话，人物始终双唇闭合。\noverall_soundscape: 室内安静底噪。", "genre": "live-action", "durationSec": 6, "resolution": "1080P"},
				"output": map[string]any{
					"fields":  []map[string]any{{"name": "passed", "type": "boolean", "description": "是否通过全部强制检查"}, {"name": "estimatePoints", "type": "number", "description": "预估积分"}, {"name": "errors", "type": "array", "description": "阻断错误列表"}, {"name": "warnings", "type": "array", "description": "风险提示列表"}},
					"example": map[string]any{"passed": true, "estimatePoints": 60, "errors": []any{}, "warnings": []any{}},
				},
			},
		}
		filtered := all
		if in.Tool != "" {
			filtered = nil
			for _, item := range all {
				if item["name"] == in.Tool {
					filtered = append(filtered, item)
				}
			}
		}
		out := map[string]any{
			"version":      "1.0.0",
			"rulesVersion": "v1",
			"interfaces":   filtered,
			"resources":    []any{},
			"prompts":      []any{},
		}
		raw, _ := json.Marshal(out)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}, out, nil
	})

	type projectsListIn struct {
		Status string `json:"status,omitempty" jsonschema:"可选状态过滤：in_progress / completed / archived"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "projects_list",
		Description: "按更新时间倒序列出云端短剧作品与基础进度，只读无副作用。",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in projectsListIn) (*mcp.CallToolResult, map[string]any, error) {
		rows, err := pool.Query(ctx, `
			SELECT id, title, genre, mode, ratio, library_status, workflow_mode
			FROM projects WHERE ($1 = '' OR library_status = $1)
			ORDER BY updated_at DESC LIMIT 50
		`, in.Status)
		if err != nil {
			return errResult("读取作品列表失败"), nil, nil
		}
		defer rows.Close()
		list := []map[string]any{}
		for rows.Next() {
			var id uuid.UUID
			var title, genre, mode, ratio, st, wf string
			if rows.Scan(&id, &title, &genre, &mode, &ratio, &st, &wf) == nil {
				list = append(list, map[string]any{
					"id": id.String(), "title": title, "genre": genre,
					"mode": mode, "ratio": ratio, "libraryStatus": st, "workflowMode": wf,
				})
			}
		}
		out := map[string]any{"projects": list}
		raw, _ := json.Marshal(out)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}, out, nil
	})

	type projectGetIn struct {
		ProjectID string `json:"projectId" jsonschema:"作品 UUID"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "project_get",
		Description: "读取指定短剧作品的配置、资产与分镜列表，不暴露模型密钥。",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in projectGetIn) (*mcp.CallToolResult, map[string]any, error) {
		pid, err := uuid.Parse(in.ProjectID)
		if err != nil {
			return errResult("无效的作品 UUID"), nil, nil
		}
		var title, genre, ratio, mode string
		if err := pool.QueryRow(ctx, `SELECT title, genre, ratio, mode FROM projects WHERE id=$1`, pid).Scan(&title, &genre, &ratio, &mode); err != nil {
			return errResult("作品不存在"), nil, nil
		}
		assets := []map[string]any{}
		if rows, err := pool.Query(ctx, `SELECT id, code, asset_type, name, status FROM assets WHERE project_id=$1 ORDER BY code`, pid); err == nil {
			for rows.Next() {
				var id uuid.UUID
				var code, atype, name, st string
				if rows.Scan(&id, &code, &atype, &name, &st) == nil {
					assets = append(assets, map[string]any{"id": id.String(), "code": code, "type": atype, "name": name, "status": st})
				}
			}
			rows.Close()
		}
		clips := []map[string]any{}
		if rows, err := pool.Query(ctx, `SELECT id, code, duration_sec, final_status FROM clips WHERE project_id=$1 ORDER BY sort_order, code`, pid); err == nil {
			for rows.Next() {
				var id uuid.UUID
				var code, st string
				var dur int
				if rows.Scan(&id, &code, &dur, &st) == nil {
					clips = append(clips, map[string]any{"id": id.String(), "code": code, "durationSec": dur, "status": st})
				}
			}
			rows.Close()
		}
		out := map[string]any{
			"project": map[string]any{"id": pid.String(), "title": title, "genre": genre, "ratio": ratio, "mode": mode},
			"assets":  assets,
			"clips":   clips,
		}
		raw, _ := json.Marshal(out)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}, out, nil
	})

	type preflightIn struct {
		PromptText  string `json:"promptText" jsonschema:"中文 H3 视频提示词正文"`
		Genre       string `json:"genre,omitempty" jsonschema:"题材：3d-guoman / live-action / urban"`
		DurationSec int    `json:"durationSec" jsonschema:"片段时长（4-15 整数秒）"`
		Resolution  string `json:"resolution,omitempty" jsonschema:"分辨率，默认 1080P"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "clip_preflight",
		Description: "执行视频提示词 13 组离线预检与积分估算，只读无副作用。",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in preflightIn) (*mcp.CallToolResult, map[string]any, error) {
		res := in.Resolution
		if res == "" {
			res = "1080P"
		}
		genre := in.Genre
		if genre == "" {
			genre = "live-action"
		}
		rep := preflight.Evaluate(preflight.CheckInput{
			PromptText:  in.PromptText,
			Genre:       genre,
			DurationSec: in.DurationSec,
			Resolution:  res,
			AudioMode:   "generate",
		})
		raw, _ := json.Marshal(rep)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}, out, nil
	})

	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil)
}

func errResult(msg string) *mcp.CallToolResult {
	raw, _ := json.Marshal(map[string]string{"error": msg})
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}},
	}
}
