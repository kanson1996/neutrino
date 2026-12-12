package i18n

// zhMessages must contain exactly the same keys as enMessages.
var zhMessages = map[string]string{
	// Hub API errors.
	"hub.err.invalid_request":           "请求无效",
	"hub.err.login_required":            "请先登录",
	"hub.err.origin_not_allowed":        "来源不被允许",
	"hub.err.too_many_attempts":         "尝试次数过多，请稍后再试",
	"hub.err.password_required":         "请输入密码",
	"hub.err.server_busy":               "服务器繁忙，请稍后再试",
	"hub.err.wrong_password":            "密码错误",
	"hub.err.too_many_enroll":           "接入尝试次数过多，请稍后再试",
	"hub.err.enroll_invalid":            "接入码无效或已过期",
	"hub.err.node_required":             "缺少节点参数",
	"hub.err.node_and_cwd_required":     "缺少节点和目录参数",
	"hub.err.text_required":             "请输入文本",
	"hub.err.key_required":              "缺少按键参数",
	"hub.err.date_invalid":              "日期格式必须为 YYYY-MM-DD",
	"hub.err.unknown_node":              "未知节点",
	"hub.err.report_not_found":          "日报不存在",
	"hub.err.report_job_not_found":      "日报任务不存在",
	"hub.err.invalid_subscription":      "订阅信息无效",
	"hub.err.lang_invalid":              "lang 必须是 en 或 zh",
	"hub.err.node_and_session_required": "缺少节点和会话参数",
	"hub.err.node_not_found":            "节点不存在",
	"hub.err.node_is_offline":           "节点离线",
	"hub.push.bad_url":                  "推送端点 URL 无效",
	"hub.push.https":                    "推送端点必须使用 https",
	"hub.push.credentials":              "推送端点不能包含凭据",
	"hub.push.no_host":                  "推送端点缺少主机名",
	"hub.push.private":                  "推送端点必须是公网地址",

	// Hub self-update and node update errors.
	"hub.update.dev_build":       "当前是开发构建（%s），不自动覆盖；确实要升级请使用 force",
	"hub.update.up_to_date":      "已经是最新版本 %s",
	"hub.update.failed":          "升级失败：%v",
	"hub.update.node_offline":    "%s 离线，无法升级",
	"hub.update.no_release":      "还没有可用的正式版本",
	"hub.update.node_up_to_date": "%s 已经是最新版本 %s",
	"hub.update.no_binary":       "hub 没有内置 %s/%s 的二进制，请在构建机执行 make dist 并放到 hub 数据目录的 dist/ 后重试",
	"hub.update.node_failed":     "%s 升级失败：%v",

	// Daily reports: facts, warnings and the generation prompt.
	"report.offline":              "%s 离线",
	"report.node_offline_run":     "%s 离线，无法运行 Claude",
	"report.claude_empty":         "%s 上的 Claude 没有返回内容",
	"report.generate_failed":      "%s 生成失败：%v",
	"report.invalid_date":         "日期无效：%v",
	"report.list_nodes_failed":    "读取机器列表失败：%v",
	"report.truncated":            "\n…（原始记录过长，已截断）",
	"report.prompt.intro":         "你是一名严谨的技术助理，负责把原始工作记录整理成中文工作日报。\n\n",
	"report.prompt.requirements":  "要求：\n",
	"report.prompt.rule_facts":    "- 只使用「原始记录」中的事实，不要编造项目、数字、文件名或结论；\n",
	"report.prompt.rule_omit":     "- 没有信息的条目直接省略，不要写“无”或“待补充”；\n",
	"report.prompt.rule_markdown": "- 直接输出 Markdown 正文，不要输出解释、前言或代码块围栏。\n\n",
	"report.prompt.date":          "日期：%s\n\n",
	"report.prompt.template":      "请严格按下面的模板组织内容：\n\n",
	"report.prompt.extra":         "\n\n额外要求（优先满足）：\n",
	"report.prompt.raw":           "\n\n原始记录：\n\n",
	"report.title":                "# 工作日报 · %s\n\n",
	"report.empty":                "今天没有采集到会话记录。\n",
	"report.fallback_node":        "节点",
	"report.fallback_session":     "会话",
	"report.cwd":                  "- 目录：`%s`\n",
	"report.prompts":              "- 需求：%s\n",
	"report.summaries":            "- 进展：%s\n",
	"report.files":                "- 改动文件：%s\n",
	"report.commands":             "- 关键命令：%s\n",
	"report.gitlog":               "- 近期提交：%s\n",
	"report.diffstat":             "- 未提交变更：%s\n",
	"report.errors":               "- 异常：%s\n",
	"report.warnings_header":      "## 采集提示\n\n",
	"report.join.prompts":         "；",
	"report.join.files":           "、",
	"report.join.commands":        "、",
	"report.join.gitlog":          "；",
	"report.join.errors":          "；",

	// Node: notifications and session errors.
	"node.hook.permission_title":             "需要你的确认",
	"node.hook.permission_body":              "Claude 需要你确认一个操作",
	"node.hook.idle_title":                   "Claude 在等你",
	"node.hook.idle_body":                    "Claude 在等你",
	"node.hook.done_title":                   "任务完成",
	"node.hook.done_body":                    "本轮已完成，可以继续安排下一步",
	"node.session.terminal_not_ready_title":  "终端未就绪",
	"node.session.prompt_not_sent":           "会话「%s」的初始消息未发送：%v",
	"node.session.new_title":                 "新会话",
	"node.session.resumed_title":             "恢复的会话",
	"node.session.terminal_not_ready":        "终端未就绪：请在终端处理信任对话框，或等待 Claude 启动完成后重试",
	"node.session.exited_immediately":        "Claude 启动后立即退出，无法发送初始消息",
	"node.session.exited_immediately_resume": "Claude 启动后立即退出，无法恢复该会话",
	"node.session.no_transcript":             "会话 %s 没有对话记录，无法继续（可能上次启动时就退出了）",
	"node.session.restore_failed":            "无法恢复会话记录 %s: %v",
	"node.session.tmux_conflict":             "tmux 会话名冲突，无法为会话 %s 创建终端",
	"node.digest.timeout":                    "事实不完整：采集超时，%d 个会话未处理",
	"node.digest.read_failed":                "无法读取会话 %s：%v",
	"node.digest.git_timeout":                "事实不完整：%s 的 git 信息采集超时",
	"node.report.prompt_empty":               "报告提示词为空",
	"node.report.timeout":                    "Claude 生成超时（%s）",
	"node.report.failed":                     "claude 执行失败：%s",
	"node.report.empty":                      "claude 没有返回内容",
	"node.upgrade.empty_target":              "升级目标版本为空",
	"node.upgrade.in_progress":               "正在升级，请稍后再试",
	"node.upgrade.download_failed":           "下载新版本失败：%v",
	"node.upgrade.install_failed":            "安装新版本失败：%v",
	"transcript.fallback_title":              "会话 %s",

	// Update package.
	"update.disabled":                  "更新检查已关闭（NEUTRINO_DISABLE_UPDATE_CHECK）",
	"update.no_release":                "%s 没有可见的 release：私有仓库请设置 NEUTRINO_GITHUB_TOKEN（或 GITHUB_TOKEN）；或者还没有打 tag 发布",
	"update.latest_query_failed":       "查询最新版本失败：%s %s",
	"update.release_no_tag":            "最新 release 没有 tag",
	"update.download_failed":           "下载失败：%s",
	"update.checksums_download_failed": "下载校验和失败：%s",
	"update.checksum_mismatch":         "校验和不匹配（期望 %s，实际 %s）",
	"update.verify_run_failed":         "新二进制无法运行：%v %s",
	"update.verify_empty_version":      "期望版本为空",
	"update.verify_parse_failed":       "无法解析新二进制的版本输出：%s",
	"update.verify_version_mismatch":   "新二进制版本不符（期望 %s，实际 %s）：%s",
	"update.checksums_missing":         "release 缺少 checksums.txt，拒绝安装",
	"update.checksums_asset_missing":   "checksums.txt 中没有 %s，拒绝安装",
	"update.backup_failed":             "备份旧二进制失败：%v",
	"update.replace_failed":            "替换二进制失败：%v",
	"update.up_to_date":                "已经是最新版本 %s",
	"update.no_asset":                  "最新版本 %s 没有 %s 的二进制",
	"update.missing_asset":             "最新版本缺少 %s 资产",

	// CLI.
	"cli.usage": `neutrino — Claude Code 的遥控器

usage:
  neu hub init     [--listen 127.0.0.1:8787] [--public-url URL] [--domain DOMAIN] [--trusted-proxies CIDRS] [--force]
  neu hub serve    [--config PATH]
  neu hub passwd   [--config PATH]
  neu node join    --hub URL --code CODE [--name NAME] [--roots PATH,PATH]
  neu node serve   [--config PATH]
  neu hooks install|uninstall [--settings PATH] [--config PATH]
  neu hook         [--config PATH]          (Claude Code 调用，不手动运行)
  neu status       [--config PATH]
  neu attach <id>  [--config PATH]
  neu doctor       [--config PATH]
  neu update       [--check] [--force] [--repo OWNER/NAME]
  neu version
`,
	"cli.update.current":    "当前版本:",
	"cli.update.latest":     "最新版本:",
	"cli.update.available":  "可升级：%s -> %s",
	"cli.update.notes":      "发布说明:",
	"cli.update.dev":        "这是开发构建（dev），不会自动覆盖；需要时用 --force",
	"cli.update.up_to_date": "已经是最新版本",
	"cli.update.upgraded":   "已升级：%s -> %s（旧版本备份为 <exe>.old）",
	"cli.update.restart":    "重启服务后生效：systemctl --user restart neu-node，或重启 hub 进程",
}
