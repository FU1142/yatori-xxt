# yatori-xxt

<img src="assets/favicon.svg" />

纯 Go 实现的学习通协议级刷课 TUI 客户端，无任何浏览器依赖

内置反代学习通自家 AI 助手复用于题目作答

![Go 1.27.5](https://img.shields.io/badge/Go-1.27.5-blue.svg?logo=go&logoColor=white)
![Nix](https://img.shields.io/badge/Nix-Flakes-964df0?logo=nixos&logoColor=white)
![SQLite](https://img.shields.io/badge/SQLite-3-yellow.svg?logo=sqlite&logoColor=white)
![License](https://img.shields.io/badge/License-GPL--3.0-green.svg?logo=github&logoColor=white)

> 基于 [yatori-go-console v2.6.2-beta.14](https://github.com/yatori-dev/yatori-go-console/tree/v2.6.2-beta.14) 的下游分支

## 与上游的差异

| 功能/特性 | yatori-go-console | yatori-xxt |
| --- | --- | --- |
| 多平台支持 | ✅ | ❌ |
| Docker | ✅ | ❌ |
| MCP 接口 | ❌ | ✅ |
| 短信验证码登录 | ❌ | ✅ |
| 二维码登录 | ❌ | ✅ |
| 多账号并发 | ✅ | ❌ |
| 课程列表 | ❌ | ✅ |
| 截止时间显示 | ❌ | ✅ |
| 任务点进度 | ✅ | ✅ |

## MCP

### 配置示例

```json
{
  "mcpServers": {
    "yatori-xxt": {
      "command": "/absolute/path/to/yatori-xxt",
      "args": ["mcp"]
    }
  }
}
```

### 工具列表

| 工具 | 输入 | 行为 |
| --- | --- | --- |
| `list_accounts` |  | 列出所有账号 |
| `list_courses` | `account_id` | 列出课程及进度 |
| `get_summary` | `account_id` | 汇总课程数和任务点进度 |
| `get_course_progress` | `account_id`、`course_key` | 查询单门课程进度 |
| `get_course_detail` | `account_id`、`course_key` | 查询章节、作业和考试 |
| `list_pending_tasks` | `account_id`，可选 `course_key` | 列出待办 |
| `list_deadlines` | `account_id`，可选 `course_key` | 按截止时间列出作业和考试 |
| `get_task_status` | `account_id`、`course_key`、`task_id` | 查询一项作业或考试 |
| `add_account` | `username`、`password` | 向账号列表添加新账号 |
| `delete_account` | `account_id` | 从账号列表删除一个账号 |
| `run_batch` | `account_id`、`kind`、`course_keys`，可选 `item_ids`、`chapter_ids`、`save_only` | 执行学习任务 |


## CLI 命令

```bash
yatori-xxt help

# 账号
yatori-xxt account list                                    # 列出账号
yatori-xxt account add --username <账号> --password-stdin  # 新增账号
yatori-xxt account delete --id <账号 ID>                   # 删除账号

# 课程
yatori-xxt courses list --account <账号 ID>                      # 列出课程
yatori-xxt courses detail --account <账号 ID> --course <课程 key> # 查询课程详情

# 任务
yatori-xxt tasks list --account <账号 ID> [--course <课程 key>] [--pending-only] # 列出任务
yatori-xxt tasks deadlines --account <账号 ID> [--course <课程 key>]             # 列出截止时间

# 配置
yatori-xxt config show            # 显示配置
yatori-xxt config set [配置参数]  # 设置配置参数

# 执行
yatori-xxt run --account <账号 ID> --kind <类型> --course <课程 key> [--item <任务 ID>] [--chapter <章节 ID>] [--save-only] # 执行任务
```

## GPL-3.0 License

您有权免费使用、修改和分发该软件。

但若将程序或其衍生作品对外发布，则**必须同样以 [`GPL-3.0`](LICENSE) 许可开源，完整公开所有修改后的源代码，并保留原始版权声明与免责条款**，确保所有使用者都能平等地获得并回馈软件的自由，而不论其分发方式为何。
