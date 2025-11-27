# PDF 论文转 TEI/JSON 服务

基于 Gin 的轻量级 Web 应用：上传 PDF 论文后，将文件转发到本地 GROBID 服务，返回原始 TEI XML 与结构化 JSON，同时提供一个极简前端页面可直接操作。

## 功能
- `POST /api/convert`：接收 PDF，调用 `http://localhost:8080/api/processFulltextDocument`（或通过环境变量配置），返回：
  - `tei`：GROBID 响应的 TEI XML 字符串
  - `tei_json`：解析后的树状 JSON（包含 `tag / attrs / text / children` 字段）
- `/`：静态页面，支持上传 PDF、展示 TEI 与 JSON。

## 环境准备
- Go 1.21+
- 运行中的 GROBID 服务（默认 `http://localhost:8080`）：
  本地部署服务方法（自己打包镜像）：
  1. 下载grobid：`https://github.com/kermitt2/grobidt`
  2. 将 `Dockerfile.delft` 中第36行 `COPY .git/ ./.git` 注释掉
  3. 运行 `docker build -t grobid:latest --file Dockerfile.delft .` 打包镜像，镜像总大小45GB左右，打包耗时1h以上
  4. 执行`docker run --rm --init -p 8080:8070 -p 8081:8071 grobid:latest`启动容器，可访问`http://localhost:8080/`查看页面

## 启动步骤
```bash
go build ./...
go run main.go
```
默认监听 `:3000`，浏览器访问 `http://localhost:3000/`。

### 可配置环境变量
| 变量 | 说明 | 默认值 |
| ---- | ---- | ------ |
| `LISTEN_ADDR` | HTTP 监听地址 | `:3000` |
| `GROBID_URL`  | GROBID 接口地址 | `http://localhost:8080/api/processFulltextDocument` |

## API 示例
```bash
curl -X POST "http://localhost:3000/api/convert" \
     -F "file=@paper.pdf"
```
响应 JSON：
```json
{
  "filename": "paper.pdf",
  "tei": "<TEI>...</TEI>",
  "tei_json": {
    "tag": "TEI",
    "children": [
      {
        "tag": "teiHeader",
        "children": [ /* ... */ ]
      }
    ]
  }
}
```

## 前端页面
- `web/index.html` 随 Gin 一并提供，上传文件后会显示两块文本区域：
  - 原始 TEI XML
  - 结构化 JSON（若解析失败，会提示并在后端日志中记录）


