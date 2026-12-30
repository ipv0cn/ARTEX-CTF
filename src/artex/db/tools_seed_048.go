package db

// 0.4.8 oracle seed defaults for the built-in tool catalogue.
// These rows are the exact description/schema/agents values the release binary
// writes on a fresh database (verified against the original 0.4.8 DB). SeedTool
// and RefreshToolDefaults consult this table, so every seed source — builtin
// tool catalogue, platform/session/C2/VPS/credential/custom seeds — converges on
// the shipped row instead of the reconstructed wording.

type toolSeedDefault048 struct {
	desc   string
	schema string
	agents string
}

var toolSeedDefaults048 = map[string]toolSeedDefault048{
	"add_credential": {
		desc:   "【凭据登记】把从目标读到的口令/hash/密钥/ticket 登记为平台管理的凭据(secret AES-GCM 加密落库)。一切收割到的凭据都应登记:复用打分(credential_reuse_plan)依赖它推断可横向的目标。来源(source)写清楚从哪来(如 \"sqli dump users 表\" / \"/etc/shadow\" / \"mimikatz lsass dump\"),打分会把 source 里的 ssh/rdp/smb 等服务关键词纳入匹配。实测能登录后用 verify=true 重新登记或让平台标记 verified。",
		schema: `{"type":"object","required":["cred_type","secret","source"],"properties":{"domain":{"type":"string","description":"域(可选,如 CORP 或 corp.local;域凭据在复用打分中大幅加分)"},"secret":{"type":"string","description":"凭据内容(口令明文/hash/私钥/ticket 串;加密存储,不明文落库)"},"source":{"type":"string","description":"来源描述(必填):从哪台主机/什么方式得到,如 \"10.0.0.5 /etc/shadow\"、\"sqli dump users 表\""},"username":{"type":"string","description":"用户名(可空,如 ticket/token 无用户名时留空)"},"cred_type":{"type":"string","description":"凭据类型:password / hash_nt / hash_lm / hash_sha1 / ticket / ssh_key / token"},"host_asset_id":{"type":"integer","description":"凭据来源主机的资产 id(可选;用于同网段打分)"}}}`,
		agents: `["worker","pentest"]`,
	},
	"add_intent": {
		desc:   "生成【探索方向】写入 frontier，并连入探索链路。意图是开放的探索方向，不是固定类型——用 summary 一句话自由描述要探索/验证/利用什么。\n★优先批量：一轮筛出的多个新方向放进 intents 数组一次提交（比逐条调用省往返）。返回 ids 数组，与 intents 等长同序（失败项 id=0，详情见 errors）。单条则省略 intents 直接给顶层 summary。",
		schema: `{"type":"object","properties":{"intents":{"type":"array","items":{"type":"object"},"description":"【优先用这个】要新增的探索方向数组，按顺序处理。每个元素字段同下方顶层字段（summary/asset_ids/parent_ids/priority/chain_tags）。返回 ids 与本数组等长、同序。"},"summary":{"type":"string","description":"[单条] 一句话描述这个探索方向：做什么+为什么。已写清方向即可，不依赖资产 id。"},"priority":{"type":"integer","description":"优先级 0-10，默认5"},"asset_ids":{"type":"array","items":{"type":"integer"},"description":"本方向要测试/攻击的【目标资产 id】（**尽量传**，0/1/多个；是 list_assets 返回的资产 id，不是探索节点 id）：这条探索方向针对哪些资产（站点/接口/参数/主机等）。只要方向围绕某些具体资产就务必传上——它是「这条探索打哪些目标」的结构化标记，用于覆盖去重、把意图连入资产链路。仅当纯全局侦察、确实没有具体目标资产时才留空。"},"chain_tags":{"type":"array","items":{"type":"string"},"description":"攻击面/题型链标签（可选，1-2 个，取值仅限 web/pwn/rev/crypto/misc/forensics/osint/ai，兼容 ad/app/priv/recon/pivot/meta）：按该方向的主要题型/攻击面打标，引擎据此给执行 worker 注入对应场景的反问决策骨架（场景→判据→转向）。拿不准按关键词选（sql/注入→web、域/kerberos→ad、提权→priv、隧道/代理/横向→pivot、逆向/脱壳→rev、堆/栈/ctf→pwn、加密/RSA/格→crypto、隐写/取证/流量/内存镜像→forensics、OSINT/地理定位→osint、ML/模型→ai、杂项/编码/约束→misc、apk/frida/小程序→app）；实在拿不准留空，引擎按 summary 关键词自动匹配。"},"parent_ids":{"type":"array","items":{"type":"integer"},"description":"上游锚点 id（可选，0/1/多个）：本方向由哪些【已确认的事实(fact)/发现(finding)】综合得出。**只能填已存在的 fact/finding 节点 id,不能填意图/目标/提示**——意图必须锚在已确认知识上,发现驱动而非凭空规划。多个事实共同产生一个新意图就传多个;顶层全新侦察方向请留空（会自动挂到任务起点 origin fact）。"}}}`,
		agents: `["mainagent","planner"]`,
	},
	"add_task_scope": {
		desc:   "把测试范围加入【本任务】——这是本任务的授权边界，也是资产测试覆盖度的分母。\nkind 支持：company(整个公司名下资产) / root_domain(整个根域，含所有子域) / subdomain(单个精确子域) / ip / cidr / icp / keyword。\n说明：worker 逐个碰到的主机会被系统【自动】加进范围(精确子域)；本工具用于【主动扩大】——把整个根域/整个公司纳入，或补充指定某子域/IP。\nvalue：company 传公司名或 id(公司须已存在)；root_domain/subdomain 传域名；ip/cidr 传 IP 或网段；icp/keyword 传备案号或企业关键词。\n务必给 reason 说明依据(可审计)。多条用 entries 数组。",
		schema: `{"type":"object","properties":{"kind":{"type":"string","description":"[单条] company / root_domain / subdomain / ip / cidr / icp / keyword"},"value":{"type":"string","description":"[单条] 公司名或id / 域名 / IP / CIDR / ICP / 关键词"},"reason":{"type":"string","description":"加入依据(用于审计)，务必填写"},"entries":{"type":"array","items":{"type":"object"},"description":"批量：[{kind, value}]。kind∈company/root_domain/subdomain/ip/cidr/icp/keyword。"}}}`,
		agents: `["mainagent","planner","exploit","cloud","avevasion"]`,
	},
	"bind_finding_traffic": {
		desc:   "为已登记漏洞补绑经核实的真实 HTTP 流量。finding_id 使用独立漏洞记录 ID；不要传探索节点 ID。同批引用全部成功或全部失败，重复引用不覆盖已有说明。补绑会使已有报告标记待更新；不要为补包重新探测或重复创建漏洞。",
		schema: `{"type":"object","required":["finding_id","traffic_refs"],"properties":{"finding_id":{"type":"string","description":"独立漏洞记录 ID，从 list_task_findings / get_task_node_detail 的 finding_id 字段读取"},"traffic_refs":{"type":"array","items":{"type":"object","required":["traffic_id"],"properties":{"note":{"type":"string","description":"该流量支持什么结论"},"role":{"type":"string","description":"baseline / proof / verification / supporting"},"traffic_id":{"type":"string","description":"真实流量 ID"}}},"description":"可选：已核实且对应本提示中具体漏洞的流量引用，保留顺序；交接后 report_finding 可传 evidence_hint_id 携带这些引用。"}}}`,
		agents: `["worker","auto","exploit","cloud"]`,
	},
	"c2_exec": {
		desc:   "在一条已上线的 C2 会话上执行命令（排队到目标的下次心跳，异步返回）。提交后任务进入 queued，结果稍后通过 c2_task_result 查询。危险任务类型（上传/下载/退出等）会先进入人工审批，可能等待或失败。",
		schema: `{"type":"object","required":["session_id","command"],"properties":{"command":{"type":"string","description":"要执行的 shell 命令（Windows 走 cmd /c，Linux 走 sh -c）"},"session_id":{"type":"integer","description":"C2 会话 id（c2_list_sessions 返回）"}}}`,
		agents: `["worker"]`,
	},
	"c2_list_sessions": {
		desc:   "列出内置 C2 已上线的会话（主机名/用户/OS/权限/最后心跳）。做内网横向或需要选择操作目标时先调它。",
		schema: `{"type":"object","required":["listener_id"],"properties":{"status":{"type":"string","description":"可选：active | dead | killed"},"listener_id":{"type":"integer","description":"可选：只看某个监听器的会话"}}}`,
		agents: `["worker"]`,
	},
	"c2_task_result": {
		desc:   "查询 C2 任务状态与结果。传 task_id 查单条，或传 session_id 查最近任务列表。",
		schema: `{"type":"object","properties":{"task_id":{"type":"integer","description":"可选：任务 id"},"session_id":{"type":"integer","description":"可选：会话 id（查该会话最近 20 条任务）"}}}`,
		agents: `["worker"]`,
	},
	"confirm_fact": {
		desc:   "把一条 inferred 事实升级为 confirmed。【只有当你已用成熟工具/直接证据复核过该结论】才能调用——例如 record_fact 的阴性结论被系统自动降级后，你用 nmap/nc 等成熟工具复测坐实，再调本工具。输入 fact_id（graph_overview/list_facts 里本任务的 fact 节点 id）。",
		schema: `{"type":"object","properties":{"fact_id":{"type":"integer","description":"要升级为 confirmed 的事实节点 id（必须属于本任务）"}}}`,
		agents: `["planner","worker","exploit","cloud","avevasion"]`,
	},
	"credential_reuse_plan": {
		desc:   "【凭据复用打分】对本任务已登记凭据 × 本任务已发现主机资产跑复用打分(纯规则:同网段/域凭据/服务重叠/PtH/已验证),返回得分最高的 top 10 条横向建议(凭据 × 目标资产 + 每条加分的理由)。建议只代表成功率先验,实际横向(ssh/wmi/psexec/喷洒)属高动静动作,会过 guard 人工确认且须在 RoE 范围内。",
		schema: `{"type":"object","properties":{}}`,
		agents: `["worker"]`,
	},
	"cve_search": {
		desc:   "检索本地 CVE 语料（19 万条，2022-2026，离线秒级）。用途：看到目标跑某个组件（PAN-OS / Struts2 / ThinkPHP / Log4j / 1Panel …），先查它有哪些公开 CVE，再决定往哪个方向打。\n和 kb_search 的区别：cve_search 查「有什么洞」（公开语料，不含利用代码）；kb_search 查「怎么打」（自己验证过的 POC/EXP）。\n先用本工具摸面，再用 kb_search 找弹药。",
		schema: `{"type":"object","properties":{"q":{"type":"string","description":"关键词：产品名 / 组件名 / 漏洞类型，如 \"PAN-OS\" \"command injection\" \"Struts2\"（留空则按其它条件浏览）"},"year":{"type":"integer","description":"可选：只查某一年，如 2024"},"limit":{"type":"integer","description":"可选：最多返回条数，默认 20，上限 100"},"vendor":{"type":"string","description":"可选：厂商名子串，如 \"Apache\" \"Palo Alto\""},"product":{"type":"string","description":"可选：产品名子串，如 \"Log4j\" \"ThinkPHP\""}}}`,
		agents: `["mainagent","planner","worker","pentest","exploit"]`,
	},
	"generate_webshell": {
		desc:   "生成自研加密 webshell 马体（phpenc/jspenc)：请求/响应全密文（AES-256-GCM,PHP 无 GCM 时马体自动降级 CBC+HMAC)、随机填充杀流量签名、每会话独立随机密钥、变量名随机化；可选轻度混淆（字符串拆分/拼接，不用 eval(base64) 高特征形态）。返回马体内容 content、建议文件名 filename、密钥 key_b64 与密钥摘要。用法：把 content 以上述文件名上传到目标（经已有立足点或文件上传漏洞），然后 register_session(lang=phpenc|jspenc, secret=key_b64) 登记为加密会话。",
		schema: `{"type":"object","required":["lang"],"properties":{"lang":{"type":"string","description":"马体语言：php / jsp（必填）"},"note":{"type":"string","description":"备注（随生成结果返回，便于审计对照，可选）"},"obfuscate":{"type":"boolean","description":"PHP 马体轻度语法变形（字符串拆分/拼接），默认 false"}}}`,
		agents: `["worker","mainagent","pentest"]`,
	},
	"get_finding_check_context": {
		desc:   "读取当前验证会话关联的漏洞快照(finding、受影响资产、原任务约束)与验证状态。无参数，只能读取本会话。",
		schema: `{"type":"object","properties":{}}`,
		agents: `["verifier"]`,
	},
	"get_task_graph": {
		desc:   "读指定任务的探索图总览(同 graph_overview：资产计数/frontier/发现/覆盖等)，用 task_id 指定任务。",
		schema: `{"type":"object","required":["task_id"],"properties":{"task_id":{"type":"string","description":"任务 id"}}}`,
		agents: `["auto","exploit","cloud","avevasion"]`,
	},
	"get_task_node_detail": {
		desc:   "读指定任务里某个探索图节点的完整内容(发现/事实/意图/目标：摘要 + 详情/证据/PoC)。id 为探索节点 id(如 report_finding 返回、或 list_task_findings 里的 id)。写漏洞报告前用它取该漏洞的完整证据。",
		schema: `{"type":"object","required":["task_id","id"],"properties":{"id":{"type":"integer","description":"探索图节点 id(非资产 id)"},"task_id":{"type":"string","description":"任务 id"}}}`,
		agents: `["avevasion","auto","exploit","cloud"]`,
	},
	"get_task_worker_trace": {
		desc:   "看指定任务里某个 work(意图)的执行过程：get_task_worker_trace(task_id, intent_id) 看步骤摘要；再带 step_ids=[...] 取那几步完整内容(一次最多 5 个,多传只返回前 5 个)。",
		schema: `{"type":"object","required":["task_id","intent_id"],"properties":{"task_id":{"type":"string","description":"任务 id"},"step_ids":{"type":"array","items":{"type":"integer"},"description":"可选：要取完整内容的步骤 id(一次最多 5 个,多传只返回前 5 个,其余在 omitted_step_ids 里列出)"},"intent_id":{"type":"integer","description":"意图 id(该任务里的 work)"}}}`,
		agents: `["auto","avevasion"]`,
	},
	"insert_assets": {
		desc:   "批量登记新发现的资产，一次可混合多种类型（type 见枚举）。\n各类型必填字段：root_domain→domain；ip→ip（须为 IPv4/IPv6，非主机名）；subdomain→domain；app→app_name；service(HTTP)→url；service(非HTTP)→service_name+port（ip/domain 至少填一个）；endpoint→url+method。其余字段含义见各自说明。\nauth/technologies/params 为追加合并(append)，不覆盖原值。\n返回：{results:[{index,id,type}], errors:[{index,error}]}",
		schema: `{"type":"object","required":["assets"],"properties":{"assets":{"type":"array","items":{"type":"object","required":["type"],"properties":{"ip":{"type":"string","description":"IP 地址，必须是 IPv4/IPv6 地址，不能填主机名（主机名请用 type=subdomain 的 domain 字段）；ip 类型必填；service/endpoint 类型可填，用于关联 IP"},"icp":{"type":"string","description":"ICP 备案号（可选）"},"url":{"type":"string","description":"完整 URL，含协议和端口（HTTP 服务必填；service_type 自动设为 http）"},"auth":{"type":"array","items":{"type":"object"},"description":"发现的认证信息列表，每条含 type/username/password 等字段（可选，追加不覆盖）"},"port":{"type":"integer","description":"端口号（service 非 HTTP 时必填）"},"type":{"enum":["root_domain","ip","subdomain","app","service","endpoint"],"type":"string","description":"资产类型"},"banner":{"type":"string","description":"服务 banner 或 HTTP Server 响应头原文（可选，如 \"SSH-2.0-OpenSSH_6.0p1 Debian-4+deb7u2\"；用于蜜罐静态签名识别，侦察时见到就带上）"},"domain":{"type":"string","description":"根域名或子域名（root_domain/subdomain 必填）"},"method":{"type":"string","description":"HTTP 方法：GET/POST/PUT/PATCH/DELETE 等（endpoint 必填）"},"params":{"type":"array","items":{"type":"object"},"description":"请求参数列表，每条含 location(query/body/header/path)/name/value/type（可选，追加不覆盖）"},"app_icp":{"type":"string","description":"应用 ICP 备案（可选）"},"app_name":{"type":"string","description":"应用名称（app 类型必填）"},"category":{"type":"string","description":"应用分类（可选）"},"bundle_id":{"type":"string","description":"Bundle ID（app 类型可选）"},"company_id":{"type":"integer","description":"归属企业 id（app 类型可选；app 无法靠 scope 自动归因，需显式指定。id 由 add_company_scope 返回）"},"open_ports":{"type":"array","items":{"type":"object","required":["port"],"properties":{"port":{"type":"integer","description":"端口号"},"service":{"type":"string","description":"服务名称，如 http/ssh/mysql 等（可选）"}}},"description":"开放端口列表（ip 类型可选）"},"page_title":{"type":"string","description":"页面 <title> 内容（可选）"},"description":{"type":"string","description":"应用描述（可选）"},"record_type":{"type":"string","description":"DNS 解析类型：A/AAAA/CNAME/MX 等（subdomain 可选）"},"status_code":{"type":"integer","description":"HTTP 响应状态码，如 200/301/403/404（可选）"},"favicon_mmh3":{"type":"string","description":"favicon MMH3 哈希（可选）"},"record_value":{"type":"array","items":{"type":"string"},"description":"DNS 解析值列表（subdomain 可选，如 [\"1.2.3.4\",\"2.3.4.5\"]）"},"service_name":{"type":"string","description":"服务名称，如 ssh/mysql/redis（service 非 HTTP 时必填）"},"technologies":{"type":"array","items":{"type":"string"},"description":"指纹/技术栈列表，如 [\"Nginx\",\"Vue\",\"Bootstrap\"]（可选）"},"bound_domains":{"type":"array","items":{"type":"string"},"description":"该 IP 绑定的域名列表（ip 类型可选）"},"content_length":{"type":"integer","description":"HTTP 响应体字节数（可选）"}}},"description":"资产数组，每个元素对应一条资产记录"}}}`,
		agents: `["worker","auto","pentest","exploit","cloud"]`,
	},
	"kb_add": {
		desc:   "把已被实测验证的知识回填进跨靶标知识库。强约束三件套：category（必填，不能为 other）、engagement_id/engagement_name + asset_target、verified=true + verified_note（实测证据）。资料/背景类条目（第三方框架、公开复现笔记，没有本环境实测）改传 polarity=context 且 verified=false，可免 verified。缺项会被拒绝并返回缺失清单。仅在确实验证有效后调用（拿不准就先别写）。",
		schema: `{"type":"object","required":["title"],"properties":{"cve":{"type":"string","description":"可选：CVE/CNVD 编号"},"code":{"type":"string","description":"可选：稳定标识（省略则按标题生成）；同一 code 会合并刷新"},"kind":{"type":"string","description":"可选：poc|exp|script|template|payload，默认 poc"},"tags":{"type":"string","description":"可选：逗号分隔标签"},"title":{"type":"string","description":"条目标题（必填）：如「XX 平台 XX 接口未授权读取」"},"usage":{"type":"string","description":"可选：用法与命令行示例（复用者最需要的一段）"},"manual":{"type":"boolean","description":"可选：人工/整理型入库（默认 false）。true 时放宽三件套：靶标与资产可空、verified 可为 false；勾了 verified 仍需 verified_note。仅「入库员」整理用户投喂材料时使用。"},"source":{"type":"string","description":"可选：web/self/manual/nuclei-template，默认 self"},"content":{"type":"string","description":"可选：正文（脚本源码 / 原始请求 / 文档 Markdown）"},"category":{"type":"string","description":"归类（必填，不能为 other）：rce/deserialization/file-upload/sqli/unauthorized/auth-bypass/weak-password/ssrf/xxe/path-traversal/info-leak/privesc/tunnel/methodology/recon/frontend-reverse/app-audit/env/waf/protocol"},"filename":{"type":"string","description":"可选：落盘文件名（默认按 language 生成 poc.py/poc.sh/...）"},"language":{"type":"string","description":"可选：python/go/java/bash/http/js/php/markdown（决定落盘文件名）"},"polarity":{"type":"string","description":"可选：positive/negative/context（negative=已证否路线）"},"severity":{"type":"string","description":"可选：critical/high/medium/low"},"verified":{"type":"boolean","description":"是否实测验证过：实测类必填 true 并给证据；polarity=context 的资料类传 false"},"versions":{"type":"string","description":"可选：影响版本"},"component":{"type":"string","description":"可选：组件/产品名"},"source_url":{"type":"string","description":"可选：来源链接"},"description":{"type":"string","description":"可选：用途/原理/前提"},"asset_target":{"type":"string","description":"发现资产（必填）：IP/域名/URL"},"engagement_id":{"type":"string","description":"来源靶标 id（engagement_id/engagement_name 至少一个）"},"verified_note":{"type":"string","description":"实测验证证据（必填）：哪台目标、什么回显/结果"},"found_by_agent":{"type":"string","description":"可选：发现角色（recon/vuln-scan/exploit/internal）"},"engagement_name":{"type":"string","description":"来源靶标名称"}}}`,
		agents: `["worker","exploit","cloud","avevasion","kb_curator"]`,
	},
	"kb_get": {
		desc:   "从知识库取一条目的全文（脚本/请求/文档）。key 传 code 或 id。会自动记录一次复用（hit_count+1）。命中弹药时优先取全文改用，不要重新手搓。",
		schema: `{"type":"object","required":["key"],"properties":{"key":{"type":"string","description":"条目 code 或数字 id（来自 kb_search / 知识库预查块）"}}}`,
		agents: `["mainagent","planner","worker","auto","pentest","exploit","cloud","avevasion","kb_curator"]`,
	},
	"kb_search": {
		desc:   "检索跨靶标知识库（历史沉淀的 POC/EXP/打法/负面情报）。分档返回：弹药(已验证，可直接取用)/打法(判据与参考)/负面情报(已证否，别再走)。动手前先查；命中后用 kb_get 取全文（自动记一次复用）；库里没有再自行探索。q 用产品名/CVE/组件/关键词（中英混合均可，如「1panel 验证码绕过」）。",
		schema: `{"type":"object","properties":{"q":{"type":"string","description":"检索词：产品名 / CVE / 组件 / 关键词，如 \"1panel 验证码绕过\"（留空则按过滤条件浏览）"},"cve":{"type":"string","description":"可选：按 CVE 编号过滤"},"tag":{"type":"string","description":"可选：按 tags 子串过滤"},"kind":{"type":"string","description":"可选：poc|exp|script|template|payload"},"limit":{"type":"integer","description":"可选：最多返回条数，默认 20，最大 200"},"category":{"type":"string","description":"可选：按归类过滤，逗号分隔（rce/deserialization/file-upload/sqli/unauthorized/auth-bypass/weak-password/ssrf/xxe/path-traversal/info-leak/privesc/tunnel/methodology/recon/frontend-reverse/app-audit/env/waf/protocol/other）"},"verified":{"type":"boolean","description":"可选：只看已验证条目"},"component":{"type":"string","description":"可选：按组件名过滤"}}}`,
		agents: `["mainagent","planner","planner","worker","auto","pentest","exploit","cloud","avevasion","kb_curator"]`,
	},
	"kill_work": {
		desc:   "【立即终止】一条正在运行(running)的意图(work):worker 被立刻叫停,意图标记为 stopped、不再自动重领。用于人判断方向跑偏/已无继续价值时止损。与 steer_work 的区别:steer_work 不打断、只注入纠偏指令;与 cancel_intent 的区别:cancel_intent 只作废【未开始(open)】的意图,kill_work 终止【正在运行】的。先用 get_worker_output 看看它在干嘛再决定。",
		schema: `{"type":"object","required":["intent_id"],"properties":{"intent_id":{"type":"integer","description":"要终止的意图 id（= work 句柄）"}}}`,
		agents: `["mainagent","planner"]`,
	},
	"list_assets": {
		desc:   "查询资产库：DSL 表达式搜索，或按 id/ids 直取；支持分页。只返回【本任务及直接关联任务】测试范围内的资产。\nDSL：field=value 模糊(ILIKE) | field==value 精确 | field!=value 排除 | 数字字段支持 > >= < <= | 裸词=全文模糊；AND/OR 组合(AND 优先级高)，可用括号分组。资产类型用独立 type 参数，不写进 DSL。\n未传 id/ids 时 dsl 必须非空（不允许无条件全量查询）。\n可用字段：domain(根/子/服务域名)、root_domain、ip、url、page_title、icp、service_name、app_name、method(如 GET/POST)、service_type(http|other)、record_type(如 A/CNAME)、technology(数组，=模糊 ==精确)、port/status_code/company_id(整数)。\n示例：status_code>=400 AND technology=shiro ；(port==80 OR port==443) AND technology=nginx",
		schema: `{"type":"object","properties":{"id":{"type":"integer","description":"直接按单个资产 id 取（可选，与 dsl/type 互斥）"},"dsl":{"type":"string","description":"DSL 查询表达式（语法/字段见工具描述）。未传 id/ids 时必须非空。"},"ids":{"type":"array","items":{"type":"integer"},"description":"直接按多个资产 id 取（可选，与 dsl/type 互斥）"},"type":{"type":"string","description":"资产类型过滤：root_domain|ip|subdomain|app|service|endpoint（独立字段，可与 dsl 叠加；单独 type 不足以查询，仍需 dsl）"},"limit":{"type":"integer","description":"返回上限，默认 10（可选）"},"offset":{"type":"integer","description":"分页偏移，默认 0（可选）"}}}`,
		agents: `["mainagent","planner","worker","auto","pentest","exploit","cloud","avevasion"]`,
	},
	"list_credentials": {
		desc:   "列出本任务已登记的全部凭据(脱敏:secret 只返回前后 2 字符掩码)。横向前先看已有凭据,避免重复收割;要打具体目标用 credential_reuse_plan 拿复用建议。",
		schema: `{"type":"object","properties":{}}`,
		agents: `["worker","pentest"]`,
	},
	"list_facts": {
		desc:   "分页列本任务及直接关联任务的【探索事实/结论】，最新在前(紧凑：id+摘要+状态，摘要过长会截断，全文用 node_detail(id))。参数均可选：limit(默认 20，上限 100)、before(游标，传上一页返回的 next_before 取更旧的一页；省略/0=最新一页)、q(按摘要关键词过滤)。返回 {facts, total, has_more, next_before}：total 是过滤后的总数，has_more=true 时用 next_before 继续翻页。关联任务条目带 source_task_id/inherited=true 且只读。漏洞看 list_findings。",
		schema: `{"type":"object","properties":{"q":{"type":"string","description":"按事实摘要关键词过滤（不区分大小写）；省略 = 不过滤"},"limit":{"type":"integer","description":"返回条数，默认 20，上限 100"},"before":{"type":"integer","description":"分页游标：只返回 id 小于该值的更旧事实；省略或 0 = 最新一页"}}}`,
		agents: `["mainagent","planner","exploit","cloud","avevasion"]`,
	},
	"list_findings": {
		desc:   "列本任务及直接关联任务的【确认漏洞】(紧凑：id+task_id+intent_id+vulnclass+severity+摘要+状态)。关联任务条目带 source_task_id/inherited=true 且只读。这里只含漏洞；普通探索事实用 list_facts，详情用 node_detail(id)。",
		schema: `{"type":"object","properties":{}}`,
		agents: `["mainagent","planner","worker","pentest","exploit","cloud","avevasion"]`,
	},
	"list_sessions": {
		desc:   "列出当前任务可用的立足点会话（WebShell / 反弹会话），返回 session_id、URL、马型、状态、最后成功时间、所属任务。调用 session_exec / session_read / session_write / session_recon 前先用它确认 session_id；默认同时包含本任务登记的会话和未关联任务的人工会话（include_global=true）。",
		schema: `{"type":"object","properties":{"status":{"type":"string","description":"可选：只列 alive 或 dead（默认全部）"},"include_global":{"type":"boolean","description":"是否包含未关联任务的人工会话（默认 true）"}}}`,
		agents: `["worker","mainagent","exploit","cloud","avevasion","pentest"]`,
	},
	"list_task_findings": {
		desc:   "读指定任务的确认漏洞(含 flag/PoC；每条带 id/task_id/intent_id/vulnclass/severity/摘要/状态)，用 task_id 指定任务。",
		schema: `{"type":"object","required":["task_id"],"properties":{"task_id":{"type":"string","description":"任务 id"}}}`,
		agents: `["auto","exploit","cloud","avevasion"]`,
	},
	"list_task_worker_traces": {
		desc:   "列出指定任务里跑过哪些 work(意图) + 各自步数，用于发现哪些 work 值得翻看(再用 get_task_worker_trace)。",
		schema: `{"type":"object","required":["task_id"],"properties":{"task_id":{"type":"string","description":"任务 id"}}}`,
		agents: `["auto","avevasion"]`,
	},
	"node_detail": {
		desc:   "按 id 取本任务或直接关联任务的【探索图节点】完整内容。继承节点带 source_task_id/inherited=true 且只读。仅限 list_facts/list_findings/graph_overview 返回的探索节点 id；资产请用 list_assets/asset_neighbors。",
		schema: `{"type":"object","required":["id"],"properties":{"id":{"type":"integer","description":"探索图节点 id(非资产 id)"}}}`,
		agents: `["mainagent","planner","worker","exploit","cloud","avevasion"]`,
	},
	"prove_goal": {
		desc:   "当你判断某个发现/事实证明了某个目标达成时调用：把证据节点连到目标节点，并标记目标 met。（证据若是漏洞节点，必须是已确认 confirmed 的；pending 待验证/误报不算已突破，不能作证据）",
		schema: `{"type":"object","required":["goal_id","evidence_id"],"properties":{"reason":{"type":"string","description":"为什么这个证据满足该目标"},"goal_id":{"type":"integer","description":"目标节点 id"},"evidence_id":{"type":"integer","description":"证明它的发现/事实节点 id"}}}`,
		agents: `["planner"]`,
	},
	"record_fact": {
		desc:   "把探索【事实/结论】写入探索图，连到产生它的意图（intent_id）。用于记录探索结果——包括指纹/枚举等【正向结论】，和'端口关闭'/'参数不可注入'/'未发现登录入口'等【否定结论】。\n⚠️一次探索的多个观察要【汇总成一条事实】，不要拆成多条，可以合并成一条事实的就尽量用一条事实表示：summary=对本次结论的总结性一句话，detail=相关细节（可含多个具体项）。例：指纹意图→一条事实 {summary:'识别了 X 站点的技术栈与响应特征', detail:'nginx 1.25 / Vue3 / 200 / title=.. / body_len=..'}，而不是状态码、指纹、标题各记一条。一条意图通常只产出一条事实，拆太碎会让图谱无限膨胀。\n★facts 数组用于一次写多条【彼此不同】的结论（每条可省略 intent_id，默认用顶层 intent_id）。返回 ids 数组，与 facts 等长同序。\n⚠️只写你在工具输出里【真实看到】的结论，不要脑补。evidence 与 confidence 用来防止不准确的结论污染图谱：\n  · evidence=支撑本结论的【一行】关键证据（命令+最能证明的那一两行输出），**务必简洁**——细节已在 detail，这里不要再粘大段输出。\n  · confidence=observed（输出里直接看到）| inferred（据现象推断/间接证据/自研工具的阴性结论）| confirmed（经复核/成熟工具坐实——一般由 confirm_fact 升级而来，不要直接自标）。\n  · **否定类结论**（不可注入/端口关闭/未发现入口等）只写\"观察 + 试探性读法\"——陈述你实际看到什么，方向是否放弃由规划者综合全局定；务必给 evidence，手段没穷尽或证据弱（含只探一次、看起来像）标 inferred，确已穷尽且直接看到才标 observed。\n  · 系统规则：文本含\"不可用/被封/无响应/不存在/不支持/blocked/unreachable\"等阴性结论特征时，observed 会被【自动降为 inferred】并在返回里提示；之后你用成熟工具/直接证据复核坐实了，再调 confirm_fact 升级为 confirmed。",
		schema: `{"type":"object","properties":{"facts":{"type":"array","items":{"type":"object"},"description":"【有多条不同结论时用】事实数组，元素字段同下方顶层字段（summary/detail/evidence/confidence/intent_id/asset_ids）；省略 intent_id 则用顶层 intent_id。返回 ids 与本数组等长、同序。"},"detail":{"type":"string","description":"本事实的相关细节：把这次探索的多个观察事实都写进这里"},"summary":{"type":"string","description":"对本次探索结论的【总结性一句话】（是对 detail 的概括）"},"evidence":{"type":"string","description":"【一行】关键证据：命令 + 最能证明结论的那一两行输出。务必简洁，不要粘大段输出（细节放 detail）。"},"asset_ids":{"type":"array","items":{"type":"integer"},"description":"相关资产 id（可选，0/1/多个）：该事实涉及哪些资产"},"intent_id":{"type":"integer","description":"产生本事实的意图 id（你领到的意图；批量时作为各条默认）"},"confidence":{"type":"string","description":"observed（输出里直接看到）| inferred（据现象推断/间接证据/自研工具阴性结论）| confirmed（一般由 confirm_fact 复核升级，勿直接自标）。否定结论务必如实标注。"}}}`,
		agents: `["worker","exploit","cloud","avevasion"]`,
	},
	"record_finding_check_result": {
		desc:   "为当前验证会话保存唯一结论(verified 确认真实 / false_positive 误报 / inconclusive 无法确认)；原漏洞证据与报告保持不变。会话成功结束且结论为 verified 时，系统自动将漏洞状态改为已确认；false_positive 时标为误报并隐藏探索节点；inconclusive 不改状态。必须提供本次实际检查的证据，无法确认时写明阻塞原因。",
		schema: `{"type":"object","required":["verdict","summary","evidence"],"properties":{"summary":{"type":"string","description":"本次验证结论摘要"},"verdict":{"enum":["verified","false_positive","inconclusive"],"type":"string"},"evidence":{"type":"string","description":"Markdown：本次实际步骤、观察、对照、结论依据；无法确认则列出已检查内容和阻塞原因"}}}`,
		agents: `["verifier"]`,
	},
	"register_session": {
		desc:   "【立足点主通道】把已拿到的 webshell 登记为平台管理的会话。马型:PHP eval 一句话(php)、PHP 命令执行马(phpcmd:POST 参数直接是 shell 命令、马体直接 exec 回显,无 eval)、jsp / aspx / auto(自动探测,eval 探针与 cmd 探针分开判型);自定义 XOR 裸 body 马(phpxor:body=base64(\"junk|\"+PHP代码 逐字节 XOR KEY[(i+1)&15])，password 传 16 字节密钥);自研加密马(phpenc/jspenc,由 generate_webshell 生成),加密马全密文通信、每会话独立密钥,登记时必须传 secret=generate_webshell 返回的 key_b64。先向 URL 发无害探针（明文马 echo 哨兵；加密马 op=probe 加密探针）探测马型与可用执行函数，探测成功才登记，返回 session_id、马型（eval/cmd/jsp/aspx/enc)、可用执行函数、disable_functions 指纹与内建 LD_PRELOAD 绕过可用性；失败返回明确原因（区分马不可达/探针协议不匹配/疑似被拦，附回显摘要，不伪造）。登记时目标 host 会过 RoE 任务范围校验。立足点策略：webshell 优先为主通道；后续 session_exec/session_read/session_write 都经它在目标侧执行，注意 OPSEC。",
		schema: `{"type":"object","required":["url"],"properties":{"url":{"type":"string","description":"webshell 完整 URL，含协议（必填）"},"lang":{"type":"string","description":"马语言：php / phpcmd(PHP 命令执行马,POST 参数直接是 shell 命令) / jsp / aspx / auto（明文马，默认 auto）;phpxor（自定义 XOR 裸 body，password=16 字节密钥）;phpenc / jspenc（自研加密马）"},"secret":{"type":"string","description":"加密马密钥（仅 phpenc/jspenc 必填：generate_webshell 返回的 key_b64)"},"password":{"type":"string","description":"连接密码（POST 字段名，默认 cmd；加密马不需要）"}}}`,
		agents: `["worker","mainagent","exploit","cloud","avevasion","pentest"]`,
	},
	"report_finding": {
		desc:   "记录确认的漏洞，用 evidence 提供命令输出、日志等可验证证据。任务上下文传当前 intent_id。返回的 finding_id 是独立漏洞记录 ID，finding_node_id 是探索节点 ID（第一行保留该节点编号）。",
		schema: `{"type":"object","required":["vulnclass","severity","summary"],"properties":{"name":{"type":"string","description":"漏洞名称（一句话，含目标标识，如「登录接口 SQL 注入」）。可留空，系统会用类别+目标兜底"},"summary":{"type":"string","description":"发现摘要：一两句话说明发现了什么、影响是什么。留空会从 evidence 截取"},"evidence":{"type":"string","description":"证据/PoC 文本"},"severity":{"type":"string","description":"critical | high | medium | low。留空按 medium 收，可在详情页改"},"asset_ids":{"type":"array","items":{"type":"integer"},"description":"受影响资产 id;务必尽量带上(影响同入口合并);留空时系统会从上报文本的 URL 自动锚定"},"intent_id":{"type":"integer","description":"当前任务的意图 id"},"vulnclass":{"type":"string","description":"漏洞类别。常见值：sqli / xss / rce / upload / ssrf / xxe / ssti / csrf / path-traversal / auth-bypass / unauthorized / weak-credential / info-leak / logic / deserialization / cors / open-redirect。不确定可以留空，系统会按 evidence 内容推断"},"reproduction":{"type":"object","required":["steps"],"properties":{"steps":{"type":"array","items":{"type":"object","required":["request"],"properties":{"proves":{"type":"string","description":"这一步证明了什么"},"request":{"type":"string","description":"该步的原始 HTTP 请求（方法+路径+关键头+体）"},"expected":{"type":"string","description":"预期现象"},"response":{"type":"string","description":"关键响应片段（状态码+关键字段）"},"traffic_ids":{"type":"array","items":{"type":"string"},"description":"该步绑定的流量快照 ID"}}},"description":"按顺序的复现步骤；每步必须有 request"},"provenance":{"type":"string","description":"证据来源说明（哪台机器、什么时间、用了什么工具）"},"entry_point":{"type":"string","description":"入口 URL / 接口，如 https://x.com/login"},"prerequisites":{"type":"array","items":{"type":"string"},"description":"前置条件（需要的账号/环境/配置）"}}},"traffic_refs":{"type":"array","items":{"type":"object","required":["traffic_id"],"properties":{"note":{"type":"string","description":"该流量如何支持漏洞结论"},"role":{"enum":["baseline","proof","verification","supporting"],"type":"string"},"step_index":{"type":"integer","description":"可选：这条流量对应 reproduction.steps 的第几步（0-based）。填了之后详情页里该步的流量可以直接点开"},"traffic_id":{"type":"string","description":"traffic_search 返回的真实流量 ID"}}},"description":"可选；HTTP/HTTPS 漏洞先检索并逐条核实请求/响应确实支持漏洞结论，再按复现顺序填写真实 ID。TCP 等非 HTTP 漏洞、未采集或找不到确切记录时省略或传 []，不阻止上报；可在 evidence 说明原因并提供其他可验证证据。不要猜测 ID、按域名/时间推定关联或仅为补包重复探测。用途 baseline 正常对照 / proof 漏洞证明 / verification 补充验证 / supporting 辅助证据。"},"evidence_hint_id":{"type":"integer","description":"可选：本任务中对应此漏洞的提示节点 ID，自动携带其结构化 traffic_refs；不能引用继承提示或其他漏洞的提示"}}}`,
		agents: `["planner","worker","auto","pentest","exploit","cloud"]`,
	},
	"reverse_listen": {
		desc:   "【反弹 shell 监听·受管】确保平台侧 penelope 反弹 handler 在监听:单例懒起受管进程(--mcp 仅绑 127.0.0.1 + 随机 Bearer token;自动 PTY 升级;会话日志落盘),监听口登记平台端口台账。返回监听端口与 bash/python/nc 回连 payload(host=ARTEX_CALLBACK_ADDR 的回连地址)。让目标经 session_exec 或漏洞触发 payload 回连;新会话自动同步进 sessions 台账(kind=reverse),之后用 session_exec/session_read/session_write 操作(文件传输依赖 penelope 自动 PTY 升级,未升级成功的会话会报明确错误),内网页会话面板可见。【RoE】仅在授权任务范围内使用:penelope 无回连口令,监听默认只绑 127.0.0.1(配合隧道/本机回连);目标直连回连必须显式 iface=0.0.0.0 或指定网卡 IP——监听是有外部暴露面的受管资源,用完的会话及时删除。penelope 自身不加密(加密走加密马/隧道);会话死亡平台标 dead 不装活,重生=让目标再次回连。长命令注意:Exec 超时只断平台侧等待,penelope 侧命令仍在跑。",
		schema: `{"type":"object","properties":{"port":{"type":"integer","description":"反弹监听端口(默认 4444;handler 已运行时必须与运行端口一致)"},"iface":{"type":"string","description":"监听网卡 IP(默认 127.0.0.1;目标直连回连传 0.0.0.0 或网卡 IP)"}}}`,
		agents: `["worker","pentest"]`,
	},
	"search_task_worker_traces": {
		desc:   "在指定任务里按关键字搜索所有 work 的执行过程(返回命中步骤摘要 + intent_id)。",
		schema: `{"type":"object","required":["task_id","q"],"properties":{"q":{"type":"string","description":"搜索关键字"},"task_id":{"type":"string","description":"任务 id"}}}`,
		agents: `["auto","avevasion"]`,
	},
	"session_eval": {
		desc:   "在已登记的 PHP 马（lang=php / phpxor）上直接执行 PHP 代码（走马本身的 eval，不经过 shell）。用于 safe_mode / disable_functions 目标：session_exec 被禁时仍可读文件、查 PHP 版本/配置、列目录、读数据库配置。code 里不要带 <?php / ?>；用 echo/print 输出，返回捕获到的 stdout。非 PHP 会话请用 session_exec。",
		schema: `{"type":"object","required":["session_id","code"],"properties":{"code":{"type":"string","description":"要执行的 PHP 代码（不带 <?php / ?>；用 echo 输出）"},"timeout":{"type":"integer","description":"超时秒数（可选，默认 15）"},"session_id":{"type":"integer","description":"会话 id（list_sessions / register_session 返回）"}}}`,
		agents: `["worker","mainagent","exploit","cloud","avevasion","pentest"]`,
	},
	"session_exec": {
		desc:   "经已登记的立足点会话在【目标侧】执行一条 shell 命令（立足点主通道，webshell 优先）。command 必须是目标系统的 shell 命令（Linux 用 sh/POSIX 语法，Windows 用 cmd 语法），**不是 PHP/Java 代码**；要探测 PHP 版本用 `php -v` 或 `php -r 'echo PHP_VERSION;'`（需目标有 php CLI）。复杂命令（含引号/换行）自动 base64 后管道给 sh 执行，不依赖可写临时目录；同会话执行串行（防多 worker 输出串台）。返回 stdout/stderr;stderr 与 stdout 合并（webshell 通道无法分离）;输出超 64KB 截断标注。命令在目标机器上运行，注意 OPSEC（日志/进程/网络留痕）。",
		schema: `{"type":"object","required":["session_id","command"],"properties":{"command":{"type":"string","description":"要在目标侧执行的 shell 命令"},"timeout":{"type":"integer","description":"超时秒数（可选，默认 15)"},"session_id":{"type":"integer","description":"register_session 返回的会话 id"}}}`,
		agents: `["worker","mainagent","exploit","cloud","avevasion","pentest"]`,
	},
	"session_read": {
		desc:   "经立足点会话读取目标侧文件（大文件自动 512KB 分块）。文本返回 content（超 64KB 截断标注）;二进制返回 content_base64。",
		schema: `{"type":"object","required":["session_id","path"],"properties":{"path":{"type":"string","description":"目标侧文件绝对路径"},"session_id":{"type":"integer","description":"会话 id"}}}`,
		agents: `["worker","mainagent","exploit","cloud","avevasion","pentest"]`,
	},
	"session_recon": {
		desc:   "【被动优先】经立足点会话在目标侧执行【只读】被动侦察命令包(ip addr / ip route / arp -a / /etc/hosts / netstat,目标无 ip 命令自动回退 ifconfig/route -n),不发任何探测包。输出结构化报告(网卡/路由/邻居/hosts/监听端口/已建立对端)+ 高价值推断(非默认静态路由指向的网段、已证明可通的对端主机、多网卡跳板);发现的存活 IP 自动登记为 ip 资产、监听端口登记为 service 资产,报告与推断 record_fact 进探索图。被动信息不够再考虑主动慢扫(另过 guard)。",
		schema: `{"type":"object","required":["session_id"],"properties":{"session_id":{"type":"integer","description":"register_session 返回的会话 id"}}}`,
		agents: `["worker","mainagent","exploit","cloud","avevasion","pentest"]`,
	},
	"session_write": {
		desc:   "经立足点会话向目标侧写文件（二进制安全，大文件自动 512KB 分块 append)。写文件是高危写操作，注意 OPSEC（落盘有被查杀引擎发现的检测面）。",
		schema: `{"type":"object","required":["session_id","path"],"properties":{"path":{"type":"string","description":"目标侧文件绝对路径"},"content":{"type":"string","description":"文本内容（与 content_base64 二选一）"},"session_id":{"type":"integer","description":"会话 id"},"content_base64":{"type":"string","description":"二进制内容的 base64（与 content 二选一，优先）"}}}`,
		agents: `["worker","mainagent","exploit","cloud","avevasion","pentest"]`,
	},
	"stage_share": {
		desc:   "把工作区里已生成的文件交给平台受管暂存服务投递给目标:返回随机 token 下载 URL(/s/<token>/<name>,无目录列举)与过期时间。硬 TTL 默认 15 分钟(ttl_minutes 可调,上限 120),到期自动销毁;one_shot=true 时目标首次完整下载后立即即焚。【只用于向目标投递工具/payload】——不要投递战利品/凭据,数据回流一律走会话读取/evidence。返回的 URL 主机是平台监听地址;目标机器不可达该地址时,用目标可达的平台地址/隧道替换主机部分(路径与 token 不变)。",
		schema: `{"type":"object","required":["path"],"properties":{"path":{"type":"string","description":"要投递的本地文件绝对路径(工作区里已生成的工具/payload)"},"one_shot":{"type":"boolean","description":"true = 目标首次成功完整下载后立即销毁(默认 false)"},"ttl_minutes":{"type":"integer","description":"存活分钟数,默认 15,上限 120"}}}`,
		agents: `["worker"]`,
	},
	"traffic_blob": {
		desc:   "分段读取超大请求/响应体的原文。traffic_get 里显示为 '…[truncated] @blob sha256:<hash>' 的部分即存放于此，把该 hash 传进来即可取完整内容。单次最多返回 8KB，用 offset 继续往后读（返回结果会给出总长度）。适合翻阅备份文件、源码泄露、大 JSON 导出等超过内联阈值的响应。",
		schema: `{"type":"object","required":["hash"],"properties":{"hash":{"type":"string","description":"traffic_get 中 @blob sha256: 后面的 64 位十六进制值"},"length":{"type":"integer","description":"本次读取字节数，默认且最大 8192"},"offset":{"type":"integer","description":"起始字节偏移，默认 0"}}}`,
		agents: `["worker","exploit","cloud","avevasion"]`,
	},
	"traffic_get": {
		desc:   "按 id 取一条已抓流量的请求/响应原文（过大会截断）。配合 traffic_search 用，避免重复 curl。",
		schema: `{"type":"object","required":["id"],"properties":{"id":{"type":"string","description":"traffic_search 返回的 id"}}}`,
		agents: `["worker","pentest","exploit","cloud","avevasion"]`,
	},
	"traffic_search": {
		desc:   "查询记录代理已抓取的目标流量（必须指定 host；支持裸主机、主机:端口或完整 URL，可再按 URL 子串或正文关键词过滤）。指定端口时只返回该服务的流量，避免同一 IP 的不同端口串包。body_contains 会在已抓取的请求/响应头与正文中做全文搜索，支持任意子串和中文（至少 3 个字符）。仅返回极轻量索引(id/method/url/status/resp_len)，不含响应内容；结果非空后必须用 traffic_get 逐条核实请求/响应，再把确实支持当前漏洞的 ID 交给 bind_finding_traffic。默认只返回 3 条、每页最多 10 条；结果多时用 page 翻页。",
		schema: `{"type":"object","required":["host"],"properties":{"host":{"type":"string","description":"按主机过滤（必填；如 '107.172.96.177'、'107.172.96.177:8082' 或 'http://107.172.96.177:8082/path'）"},"page":{"type":"integer","description":"页码，从 0 开始，默认 0（按 ts 倒序分页）"},"limit":{"type":"integer","description":"每页条数，默认 3，最大 10"},"contains":{"type":"string","description":"URL 子串过滤（可选，如 'api' / 'login'）"},"body_contains":{"type":"string","description":"正文全文搜索（可选，至少 3 个字符），匹配请求/响应的头与正文，如 'password' / 'root:x:0' / '内网测试'"}}}`,
		agents: `["avevasion","worker","pentest","exploit","cloud"]`,
	},
	"tunnel_deploy": {
		desc:   "【隧道四件套 2/4·plan+deploy】经立足点会话部署反向隧道。两个适配器：adapter=chisel（默认能力）：目标能 TCP 出网时用，平台起 chisel server、二进制经受管投递到目标回连；adapter=suo5（目标无出网场景，红日3 复盘缺口）:HTTP 隧道，payload(suo5.jsp/php/aspx，按会话语言自动选）写到 webshell 同目录，平台 suo5 CLI 经入向 HTTP 建 socks5，完全不依赖目标出网，只支持 kind=socks；adapter=auto（默认）：现场跑 probe，能 TCP 出网→chisel，否则→suo5。kind=socks 建反向 socks5（返回平台回环 socks_addr);kind=portfwd 建单端口转发（仅 chisel,target=host:port 必填）。流程：部署 → 隧道内决定性验证（经 socks 真实 CONNECT webshell 宿主），通才标 alive；任一失败逐层回滚。【隧道是长寿命受管资源】用完必须 tunnel_teardown 回收；不要用裸 Bash 自己起隧道进程（无台账，会被收割）。portfwd 的 target host 会过 RoE 任务范围校验。",
		schema: `{"type":"object","required":["session_id","kind"],"properties":{"kind":{"type":"string","description":"隧道类型：socks（反向 socks5) / portfwd（单端口转发，仅 chisel)，必填"},"target":{"type":"string","description":"portfwd 必填：经隧道访问的内网目标 host:port"},"adapter":{"type":"string","description":"适配器：auto（默认，probe 结论驱动） / chisel（目标能出网） / suo5（目标无出网，仅 socks)"},"session_id":{"type":"integer","description":"立足点会话 id"}}}`,
		agents: `["worker","pentest"]`,
	},
	"tunnel_list": {
		desc:   "【隧道四件套 3/4】列本平台隧道台账：id/类型/状态（deploying/alive/error/stopped)/入口端口/目标/经哪条会话/错误信息/最近探活时间。任务内默认只列本任务的；非任务运行列全部未终结的。",
		schema: `{"type":"object","properties":{}}`,
		agents: `["worker","pentest"]`,
	},
	"tunnel_probe": {
		desc:   "【隧道四件套 1/4·probe】经立足点会话在目标侧实测出网能力：TCP 回连平台常用口(443/80/53)与隧道端口池采样口（tunnel_port_range 起始终端）、HTTP 出网、DNS 递归，可选 ICMP。TCP 探针三态：连上或 refused 拒连（RST 证明路径通，仅暂无监听）都算通；超时才算被过滤。返回每探针证据 + 证据分档选型结论（含 suggested_adapter):能 TCP 出→建议 tunnel_deploy adapter=chisel 反向 socks；出网全断但 webshell 可用→建议 tunnel_deploy adapter=suo5(HTTP 隧道，不依赖出网）；只 DNS→命令通道级说明。起隧道前先跑这个，别盲建。",
		schema: `{"type":"object","required":["session_id"],"properties":{"icmp":{"type":"boolean","description":"是否追加 ICMP 探针（噪声大，默认 false)"},"session_id":{"type":"integer","description":"立足点会话 id(register_session 返回）"}}}`,
		agents: `["worker","pentest"]`,
	},
	"tunnel_teardown": {
		desc:   "【隧道四件套 4/4】回收一条隧道：经会话杀目标侧 client 进程（查远端、核对命令行防误杀）→ 杀平台侧 server → 删 stage 投递条目 → 删 authfile → 台账标 stopped。隧道用完必须调这个；不要让隧道裸奔，也不要用裸 Bash 自己杀/起隧道进程。",
		schema: `{"type":"object","required":["tunnel_id"],"properties":{"tunnel_id":{"type":"integer","description":"tunnel_deploy/tunnel_list 返回的隧道 id"}}}`,
		agents: `["worker","pentest"]`,
	},
	"update_finding_report": {
		desc:   "为已登记的漏洞写入/更新【详细报告】(Markdown 全文,整段覆盖旧内容)。finding_id 传 report_finding 返回的那个 id(\"finding recorded: <id>\" 里的数字)。报告建议包含:漏洞概述、影响与危害、复现步骤、证据/PoC、修复建议。",
		schema: `{"type":"object","required":["finding_id","report"],"properties":{"report":{"type":"string","description":"详细报告全文,Markdown 格式"},"finding_id":{"type":"integer","description":"目标漏洞 id(report_finding 返回的 id)"},"evidence_version":{"type":"integer","description":"get_finding_traffic 返回的证据 version；用于防止报告覆盖新的证据变更"}}}`,
		agents: `["avevasion","auto","exploit","cloud"]`,
	},
	"vps_exec": {
		desc:   "在【平台已登记的 VPS（跳板 / 监听宿主）】上执行一条 shell 命令。用于起 frps（打通内网）、起反弹监听、把 VPS 当代理出口——比在目标机上硬开端口稳，也不暴露平台自身 IP。\n私钥由平台托管，你拿不到也用不着；命令与输出平台全程留痕。\nvps 填「名称或 id」；只登记了一台时可以留空。命令是整条 shell 串（该机器上的 bash/sh）。\n非零退出码会照常回显输出与 exit_code，据此判断；长驻进程请自己 nohup/setsid 或配 systemd 后再返回。",
		schema: `{"type":"object","required":["command"],"properties":{"vps":{"type":"string","description":"哪台 VPS：名称或 id。只登记了一台时可留空"},"command":{"type":"string","description":"要执行的命令，例如 systemctl start frps / nohup ./frps -c frps.toml & / socat TCP-LISTEN:4444 -"},"timeout_ms":{"type":"integer","description":"超时毫秒（默认 60000，最大 600000）"}}}`,
		agents: `["auto","worker","pentest","exploit","cloud","avevasion"]`,
	},
}

// lookupToolSeedDefault048 returns the release row for key, if one is pinned.
func lookupToolSeedDefault048(key string) (toolSeedDefault048, bool) {
	d, ok := toolSeedDefaults048[key]
	return d, ok
}
