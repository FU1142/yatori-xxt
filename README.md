# yatori-xxt

基于 [yatori-go-console v2.6.2-beta.14](https://github.com/yatori-dev/yatori-go-console/tree/v2.6.2-beta.14) 的下游分支 TUI 客户端，补充并增强了更多实用功能。提供持续稳定的维护，仅对超星学习通平台提供支持

![Go 1.27.5](https://img.shields.io/badge/Go-1.27.5-blue.svg?logo=go&logoColor=white)
![License](https://img.shields.io/badge/License-GPL--3.0-yellow.svg?logo=github&logoColor=white)

## 与上游的差异

> [!WARNING]
>
> **本项目尚未完成，部分功能仍在开发中（PR Welcome）**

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
| 内置题库 | ❌ | ✅ |

## GPL-3.0 License

您有权免费使用、修改和分发该软件。

但若将程序或其衍生作品对外发布，则**必须同样以 [`GPL-3.0`](LICENSE) 许可开源，完整公开所有修改后的源代码，并保留原始版权声明与免责条款**，确保所有使用者都能平等地获得并回馈软件的自由，而不论其分发方式为何。

## 本地 MCP

程序通过标准输入和标准输出提供本地 MCP 服务。将 MCP 客户端的启动命令设置为可执行文件路径，并添加 `mcp` 参数。程序使用可执行文件所在目录中的 `yatori-local.db`，与 TUI 共用数据。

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

MCP 提供账号资料、课程进度、课程详情、待办任务、截止时间和任务状态等只读查询工具。账号列表会返回明文账号和密码。工具通过本地登录会话请求课程数据。MCP 运行时独占本地数据库，请先关闭 TUI。标准输出只用于 MCP 协议，诊断日志写入标准错误。
