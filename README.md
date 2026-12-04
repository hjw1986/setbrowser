# setbrowser —— 让其他程序打开网页链接时，统一用指定浏览器打开

双击 `setbrowser.exe` 就完事：程序自己认出你指定的浏览器，把“其他程序打开网页链接”
这件事接管过来。接管之后，在 QQ、微信、Word、记事本里点链接的行为是：

- **由指定浏览器打开你点的那条链接本身**，不再被跳去别的网址。
- **只有浏览器当时没有开着**，才会先额外打开一次首页（默认 `https://www.baidu.com`），
  再打开你点的那条链接。
- 浏览器**已经开着**时，只打开链接，**不会再多堆一个百度标签**。

**不用管理员权限、不用改系统默认、不用关系统保护、不用重启，运行即生效。**

> 首页是由本程序「分两次调起浏览器」开出来的，不是把两个网址塞进一条命令。
> 因此不管浏览器对“一次传入多个网址”怎么处理，首页都不会被吞掉。

---

## 一、怎么用

把 `setbrowser.exe` 和 `config.json` 放在同一个文件夹，双击 `setbrowser.exe`。
运行过程写在同一目录的 `setbrowser.log` 里。

| 命令 | 作用 |
| --- | --- |
| 双击 `setbrowser.exe` | 立即接管网页链接，并顺带打开一次浏览器（免重启） |
| `setbrowser.exe -silent` | 只改注册表，**不打开浏览器** |
| `setbrowser.exe -auto` | 个人电脑用：登记“开机静默执行”（写本机自启项），开机只改注册表、不打开浏览器 |
| `setbrowser.exe -boot` | **网吧 / 机房 / 无盘平台用**：开机一次性静默接管 + 清理桌面，做完即退出，不写自启项 |
| `setbrowser.exe -status` | 只查看当前状态，不做修改 |
| `setbrowser.exe -restore` | 撤销接管，恢复成原来的打开方式 |
| `setbrowser.exe -install` | 进阶：把浏览器设成真正的系统默认（见第五节） |
| `setbrowser.exe -shortcut` | 只在桌面创建（或更新）快捷方式，不改注册表 |
| `setbrowser.exe -clean` | 手动：只清理桌面里其他浏览器的快捷方式，不改注册表 |

`--open "%1"` 是程序**被系统调用时**自己用的内部参数，你不需要手动运行它。

### 双击会打开浏览器，开机不会

- **双击运行**：改完注册表后，顺带用目标浏览器打开一次首页，方便立刻看到效果。
- **开机自启**：一律静默，只改注册表，**不会弹出浏览器**。
- 想让双击也不打开浏览器：用 `setbrowser.exe -silent`。
- `-open` 与 `-silent` 中写在后面的那个生效。
- 若你曾把本程序快捷方式丢进“启动”文件夹，程序会在日志里提示；建议删掉，改用 `-auto` 登记。

跑完打开 `setbrowser.log`，关键几行应类似：

```
打开方式：转交本程序 —— 先打开首页 https://www.baidu.com（仅在浏览器未运行时开一次首页），再开被点的链接
将写入打开命令: "C:\tools\setbrowser.exe" --open "%1"
  [完成] http：ProgId=MSEdgeHTM
  [完成] https：ProgId=MSEdgeHTM
完成：其他程序打开网页链接时由 夸克浏览器 打开；首页 https://www.baidu.com（仅在浏览器未运行时开一次首页）（已生效，无需重启）。
```

之后每次点链接，日志还会多出本程序被调用的记录——
浏览器没开着时（先开首页，再开链接）：

```
[open] 收到链接 "https://某网址"（首页="https://www.baidu.com" 浏览器已经在运行=false）
已调用 quark.exe 打开 https://www.baidu.com
已调用 quark.exe 打开 https://某网址
```

浏览器已经开着时（只开链接，不再开百度）：

```
[open] quark.exe 已在运行，本次只打开被点的链接，不打开首页
[open] 收到链接 "https://某网址"（首页="" 浏览器已经在运行=true）
已调用 quark.exe 打开 https://某网址
```

### 桌面快捷方式（运行后自动创建）

- 程序每次运行都会在**桌面**放一个快捷方式：双击运行、`-auto` 登记的那次、以及开机命令 `-watch` 运行后，都会自动创建或更新。
- 快捷方式默认指向 `setbrowser.exe`，双击即可再次接管；文件名默认 `设为默认浏览器.lnk`。
- 图标直接用 exe 里内嵌的浏览器图标，不需要另外放 `.ico` 文件。
- 已存在就覆盖更新，**不会重复堆出多个**同名快捷方式。
- 只想创建快捷方式、不动注册表：运行 `setbrowser.exe -shortcut`。
- 不想创建：配置里加 `"shortcut_name": "none"`。
- 想让快捷方式指向浏览器本身（而不是本程序）：配置里加 `"shortcut_target": "browser"`。
- 创建用的是系统自带的 COM 接口（`IShellLinkW`），**不依赖任何第三方库，也不需要管理员权限**。
- 这个快捷方式是**本程序自己创建的**，桌面清理时会被保留，**不会被误删**。
- 改用自定义名字（`shortcut_name`）后，程序会自动把早前用默认名建的 `设为默认浏览器.lnk`
  （确认它指向本程序或目标浏览器后）删掉，桌面上不会两个名字并存。
- 写到哪个桌面由 `shortcut_desktop` 决定：**默认 `auto`（智能单图标）——公共桌面可写就只在
  公共桌面放一个，没权限才退回用户桌面，并自动清掉另一张桌面上重复的同名/旧快捷方式**。
- Windows 桌面是“用户桌面 + 公共桌面”合并显示的：两张桌面都放同名文件时，桌面上会出现
  **两个一模一样的图标**。所以默认只放一个；要强制两边都写才用 `both`。
- 网吧 / 机房的平台开机命令常以系统或管理员身份在**登录前**执行，公共桌面（`C:\Users\Public\Desktop`）
  可写、且对所有登录用户可见，`auto` 会优先落到这里，保证登录后能看到且只有一个。
- 其它取值：`"shortcut_desktop": "user"` 只写当前用户桌面；`"public"` 只写公共桌面；
  `"both"` 两张都写（会有两个图标，一般不用）。
- 日志里会打印 `运行身份: …；将创建快捷方式到: …`，以及清掉重复副本时的
  `已删除另一张桌面上的重复快捷方式: …`，一眼能看出这次写到了哪、删了哪。

### 桌面其他浏览器的快捷方式（自动清理）

- 运行时会扫描**用户桌面和公共桌面**，把指向其他浏览器的 `.lnk` / `.url` 删掉，
  只留下目标浏览器和本程序的快捷方式。
- 触发时机：**只在开机运行时**自动清理一次——个人电脑是 `-auto` 登记后由开机的 `-watch` 执行；网吧 / 机房平台则在开机命令里直接用 `-boot` 执行。**双击运行不清理**。
- 删除前会先把原文件备份到 exe 同目录的 `_removed_shortcuts\` 里，删错了可以去那儿找回。
- 只想手动清理一次、不改注册表：运行 `setbrowser.exe -clean`。
- 不想让它动桌面：配置里加 `"remove_other_browser_shortcuts": false`。
- 判断“是不是其他浏览器”有两个依据：快捷方式**指向的 exe** 是不是系统里已注册的其他浏览器；
  或**文件名**里带 Edge、Chrome、Firefox、360、UC、Yandex 等浏览器标识词。
- 本程序自己创建的快捷方式（默认 `设为默认浏览器.lnk`）**一律保留，不会被误删**。

### 网吧 / 机房 / 无盘平台：开机命令里填 `-boot`

这类平台本身就提供“开机命令 / 启动项 / 执行客户端程序”通道，开机时会替你拉起程序，
所以**不要再用 `-auto`**（它只是往 Windows 自启项里登记，且这一次运行不清理桌面）。

- 在平台的“运行参数”里只填：`-boot`
- 它会一次性做完：静默接管链接 → 创建 / 更新桌面快捷方式 → **清理其他浏览器快捷方式**，随后立即退出，**不留驻进程**。
- 不写本机自启项，避免和平台的开机通道重复执行。
- 平台一般以系统权限执行，程序会同时清理**公共桌面**（图标通常在这）和当前用户桌面。
- 平台以系统 / 管理员身份在**登录前**执行时，`shortcut_desktop` 默认 `auto` 会优先把**唯一一个**
  快捷方式写到公共桌面，登录用户能看到、且不会出现两个图标；这同时解决了早期版本“桌面只删不建”
  （建到了运行身份自己的桌面）和“两张桌面各一个”（图标重复）两个问题。
- 日志里会打印 `运行身份: …；将创建快捷方式到: …`，用它确认这次写到了哪个桌面、有没有写成功。
- `-boot` 与 `-auto`、`-watch`、`-clean` 一样是“模式参数”，**一次只认一个，不要并排写**；
  谁写在后面就只剩谁的效果（如 `-clean -boot` 实际只跑 `-boot`）。
- 只想清理、不接管链接时才单独用 `-clean`；正常开机命令用 `-boot` 即可。

---

## 二、config.json 怎么写

### 情况一：正常安装的浏览器（写两行）

```json
{
  "display_name": "夸克浏览器",
  "home_url": "https://www.baidu.com"
}
```

- `display_name` 写浏览器名或关键词即可，中文、英文都行（"夸克""Quark""Google Chrome"都能认）。
- `home_url` 是首页地址，默认就是 `https://www.baidu.com`，写不写都一样；
  想换成别的网址就改它；填 `"none"` 表示**完全不打开首页**、只开链接。
- 路径、ProgId、进程名**完全不用填**，程序自己去系统里查。
- 认识这些中文名：夸克、360安全、360极速、火狐、谷歌、微软 Edge、猎豹、搜狗、遨游、
  百分、世界之窗、QQ 浏览器、UC、Yandex、Opera、Brave、Vivaldi……
- 换浏览器只改 `display_name` 这一行。

### 情况二：绿色版 / 便携版浏览器（补一行 exe_path）

绿色版浏览器解压即用、不写注册表，程序按名称认不到它，需要多写一行 `exe_path`：

```json
{
  "display_name": "夸克浏览器",
  "exe_path": "D:/Green/Quark/quark.exe",
  "home_url": "https://www.baidu.com"
}
```

- `exe_path` 填浏览器**主程序 exe 的完整路径**，绿色的、便携的都行。
- 分隔符直接用正斜杠 `/`，不必写成两个反斜杠，程序会自动换成 `\`。
- 也支持环境变量，如 `%ProgramFiles%/Quark/quark.exe`、`%LocalAppData%/Programs/Quark/quark.exe`。
- 程序会先校验文件是否真实存在；**不存在时不罢工**，而是忽略这条路径、退回按 `display_name` 自动查找，
  并在 `setbrowser.log` 里写明；只有当名字也认不出时才会报错。
- `prog_id` 仍不用填：程序先从注册表反查，查不到就按进程名生成（`quark.exe → QuarkHTML`）。
- 写好之后行为与安装版完全一致：默认走“链接重定向”，免管理员、免重启、运行即生效。
- 绿色版没有向系统注册，**不会出现在“默认应用”列表里**，所以 `-install`（真正设系统默认）
  对它无效；默认的接管模式不受影响。

### 情况三：多台机器安装路径不同，让程序自己扫盘找

连锁分店、网吧、机房的机器上，浏览器常是绿色版，解压位置各不相同（这家在
`G:\通用工具\谷歌浏览器\win10`，那家在 `Y:\软件\google\chrome`），写死 `exe_path`
换台机器就失效。这种情况**什么都不用写**：程序按名字找不到时，会自动扫描各盘符去找它。

```json
{
  "display_name": "谷歌浏览器",
  "home_url": "https://www.baidu.com"
}
```

- 扫描范围是**所有盘符**（C:、D:……X:、Y:、Z:，含映射的网络盘），从盘符根向下最多 4 层。
- 找什么文件由 `display_name` 决定：写“谷歌浏览器 / Chrome”就找 `chrome.exe`，
  写“Edge”就找 `msedge.exe`；也可以用 `search_exe_names` 直接指定。
- 扫描**只在“按名字也没找到”时才触发**，正常安装的浏览器用不到它，不会拖慢启动。
- 结果在进程内缓存一次，看护模式（`-watch`）不会每隔几分钟重扫一遍盘。
- 单个盘太大、扫得慢时，可用 `search_roots` 只指定要扫的盘，或调小 `search_depth`。
- 扫描过程与结果都会写进 `setbrowser.log`（含耗时与最终找到的路径）。

只扫 Y、Z 两个盘、最多向下 5 层，这样写：

```json
{
  "display_name": "谷歌浏览器",
  "home_url": "https://www.baidu.com",
  "search_roots": ["Y:\\", "Z:\\"],
  "search_depth": 5
}
```

### 情况四：自定义桌面快捷方式的名字 / 目标 / 图标

想让桌面上那个快捷方式“名字叫浏览器、图标像浏览器，但双击时运行的仍是本程序”，这样写：

```json
{
  "display_name": "谷歌浏览器",
  "home_url": "https://www.baidu.com",
  "mode": "direct",
  "remove_other_browser_shortcuts": true,
  "exe_path": "G:/通用工具/谷歌浏览器/win10/chrome.exe",
  "search_roots": ["Z:\\", "Y:\\", "X:\\", "W:\\"],
  "shortcut_name": "谷歌浏览器",
  "shortcut_icon": "browser",
  "shortcut_desktop": "auto"
}
```

- `shortcut_name` 改**名字**，`shortcut_icon` 改**图标**，`shortcut_target` 改**指向**。
- **目标和图标是两件事**：只写 `"shortcut_icon": "browser"` 时，目标仍是本程序（双击会重新接管一次），
  只是图标借用浏览器的；只有写 `"shortcut_target": "browser"`，目标才会变成浏览器本身。
- `shortcut_icon` 取值：留空=跟随目标；`browser`=浏览器图标；`self`=本程序图标；其它值=图标文件路径。

### 可选字段一览

| 字段 | 默认 | 说明 |
| --- | --- | --- |
| `display_name` | 无 | 浏览器名或关键词（夸克 / Quark / Google Chrome……）。正常安装的浏览器只写它就够。 |
| `exe_path` | 空 | **指定其他浏览器路径**：绿色版 / 便携版浏览器专用，填主程序 exe 的完整路径（可用正斜杠 `/` 或 `%环境变量%`）。正常安装的浏览器不用填，程序自动找。路径不存在时**先按相同相对路径换其它盘符重试**，仍找不到才忽略。 |
| `exe_path_retry_drives` | `true` | 按 `exe_path` 在本机找不到文件时，是否**剥掉盘符、拿相同相对路径去其它盘符试一遍**（连锁分店常见：路径一样、只是盘符不同）。填 `false` 关闭，直接进入按名字查找 / 全盘扫描。 |
| `prog_id` | 空 | 程序标识。留空时程序自动反查，查不到就按进程名生成，一般不用填。 |
| `process_name` | 空 | 进程名，留空时由 exe 文件名推断，一般不用填。 |
| `home_url` | `https://www.baidu.com` | 首页地址。填 `"none"` 表示不打开首页、只开链接。 |
| `home_mode` | `once` | 首页打开频率。`once` 只在浏览器**没开着**时开一次；`always` 每次点链接都先开首页。 |
| `redirect_url` | `"%1"` | 之后再打开的地址。默认 `"%1"` 表示就是被点的那条链接；填具体网址则固定打开该网址（不再打开原链接）。 |
| `mode` | `launcher` | `launcher` 由本程序分两次调起浏览器；`direct` 把两个网址写进一条命令（旧方案，个别浏览器会吞掉首页）。 |
| `open_delay_ms` | `1500` | launcher 模式下两次调起浏览器之间的间隔（毫秒）；浏览器冷启动慢可调大。 |
| `shortcut_name` | `设为默认浏览器` | 桌面快捷方式的文件名（不含 `.lnk`）。填 `"none"` 表示不创建。 |
| `shortcut_target` | 本程序 | 填 `browser` 时，快捷方式指向目标浏览器本身。 |
| `shortcut_icon` | 跟随目标 | 快捷方式**图标**来源：留空则“指向谁用谁的图标”；`browser` 用目标浏览器的图标，`self` 用本程序的图标，也可直接填图标文件路径（`.exe`/`.dll`/`.ico`）。**目标指向本程序、图标用浏览器，就填 `browser`。** |
| `shortcut_desktop` | `auto` | 快捷方式写到哪个桌面：`auto`=智能单图标（公共桌面可写就只写公共桌面、否则写用户桌面，并清掉另一张桌面的重复副本，**桌面只有一个图标**）；`both`=两张桌面各写一份（会出现两个图标）；`user`=只写用户桌面；`public`=只写公共桌面。 |
| `remove_other_browser_shortcuts` | `true` | 是否在**开机运行时**删除桌面里其他浏览器的快捷方式（`.lnk`/`.url`）。填 `false` 关闭。 |
| `search_all_drives` | `true` | 按名字也找不到浏览器时，是否扫描各盘符去找它的可执行文件。填 `false` 关闭（连锁分店 / 网吧的绿色版浏览器靠它自动定位）。 |
| `search_roots` | 空 | 限定扫描哪些根目录，如 `["Y:\\","Z:\\"]`；留空则扫描所有盘符。 |
| `search_exe_names` | 空 | 限定要查找的可执行文件名，如 `["chrome.exe"]`；留空则由 `display_name` 推断。 |
| `search_depth` | `4` | 扫描时从盘符根向下遍历的最大层数。 |
| `search_timeout_sec` | `30` | 一次扫描的时间上限（秒）；超时就用已找到的结果。 |

### 配置写得不规范也能读，不会整份作废

- 漏写逗号（包括 `true` / `false` / 数字后面漏的）、全角标点、没加引号的键名、路径里的
  单反斜杠，程序都会先自动修正再解析。
- 万一还是解析不了，程序会**逐字段从原文抽取**，`display_name`、`exe_path`、`home_url`、
  `shortcut_name` 等都不会被整体丢掉——不会再出现“改了名字却不生效”。
- 每次自动修正都会在 `setbrowser.log` 里留记录；若出现
  `[配置] JSON 无法解析，已改为逐字段抽取读取`，说明配置有语法错误，建议按标准 JSON 改一下。
- 日志开头会打印**实际读取的配置文件路径**和读到的 `shortcut_name`，一眼能看出是不是改错了文件。

---

## 三、首页只开一次是怎么回事

- **浏览器没开着**（比如刚开机，或你手动关掉了它）：先打开首页，隔 `open_delay_ms` 毫秒
  再打开你点的那条链接，于是浏览器里有两个标签：首页在前、链接在后。
- **浏览器已经开着**：只打开你点的那条链接，**不再新开首页标签**。
- 判断依据是程序枚举系统进程，看目标浏览器的进程（如 `quark.exe`）是否正在运行。
- 想让每次点链接都先开首页：配置里加 `"home_mode": "always"`。
- 想彻底不开首页：把 `home_url` 设成 `"none"`，就恢复成“只打开原来的链接”。

---

## 四、程序做了什么（为什么免重启）

从 Win10 1703 起，`http`/`https` 由 `UserChoice` 键决定，它带校验值 `Hash`，
且被内核驱动 `UCPD` 保护，**第三方程序直接写会被拒**——这就是“设了默认却还跳 Edge”的原因。

但 `UserChoice` 里只记了“用哪个 `ProgId`”，真正执行什么命令，取决于该 `ProgId` 下的
`shell\open\command`——**这个键不在 UCPD 的保护范围内**。程序做的正是：

1. 读出 `http`、`https` 当前生效的 `ProgId`（如 Edge 的 `MSEdgeHTM`）。
2. 在 `HKCU\Software\Classes\<ProgId>\shell\open\command` 写入
   `"<setbrowser.exe 的完整路径>" --open "%1"`（`%1` 就是别的程序传进来的那条链接）。
3. 顺带清空该键上的 `DelegateExecute`，避免命令被委托执行架空。

于是系统照旧“以为”自己在调用原来的程序，实际执行的是本程序；本程序在 `--open` 模式下
判断浏览器是否已运行，再决定要不要先开首页，最后打开 `%1`。全部只写当前用户 `HKCU`，
可随时用 `-restore` 还原。

> 因为命令里写的是**本程序的路径**，所以 `setbrowser.exe` 要一直留在原位置；
> 移动或删除后链接会打不开，此时先把它放回原位，或运行 `setbrowser.exe -restore` 还原。

---

## 五、进阶：真正设成系统默认（-install）

如果目标不是“接管链接”，而是让系统设置里也把这个浏览器认作默认，那就绕不开 `UCPD`：
需要**一次管理员授权 + 一次重启**（`UCPD` 是内核驱动，禁用后必须重启才不加载，
`sc stop` 对它无效）。执行 `setbrowser.exe -install` 走这条路：

1. 写入策略 `EnableUCPD=0`，把驱动服务 `Start` 设为 4，并禁用 `UCPD velocity` 计划任务。
2. 为 `http`、`https`、`.html`、`.htm` 写入 `UserChoice` 的 `ProgId` 和正确 `Hash`。
3. 注册登录看护，之后每次登录自动复查、被改回就改回。

`Hash` 算法移植自 Mozilla Firefox 的 `WindowsUserChoice.cpp`，不是网传的 HMAC-SHA256，
而是“MD5 前两个 DWORD 当乘子 + 自定义 scramble 循环”，见 `src/userchoice_hash.go`，
并配有一份独立实现交叉验证（`src/userchoice_hash_test.go`）。该测试可在任意平台运行，
不需要 Windows。

两条路互不影响，可按需选用；不想重启就用默认的重定向模式。

---

## 六、目录结构

```
setbrowser/
├─ setbrowser.exe            编译好的 64 位程序（GUI 子系统，无黑框，已内嵌浏览器图标）
├─ config.json               只需要改这一行
├─ README.md                 本说明
└─ src/                      源码
   ├─ main_windows.go        主体：发现浏览器、全盘扫描兜底、链接重定向、启动器、进程检测、UCPD、开机看护
   ├─ drives_windows.go      列出所有盘符（供扫描兜底使用）
   ├─ browserscan.go         全盘扫描查找浏览器可执行文件（纯 Go，可跨平台测试）
   ├─ browserscan_test.go
   ├─ pathretry.go           “同一相对路径、换其它盘符”定点重试（纯 Go，可跨平台测试）
   ├─ pathretry_test.go
   ├─ shortcut_windows.go    桌面快捷方式：直接调 COM 的 IShellLinkW 写 .lnk，无第三方依赖
   ├─ desktopclean_windows.go 桌面清理：扫桌面、读 .lnk 目标、删其他浏览器快捷方式
   ├─ desktopclean.go        桌面清理判定逻辑（纯 Go，可跨平台测试）
   ├─ desktopclean_test.go
   ├─ args.go               命令行参数解析（纯 Go，可跨平台测试）
   ├─ args_test.go
   ├─ opencommand.go         打开命令拼装与“是否开首页”的判断（纯 Go，可跨平台测试）
   ├─ opencommand_test.go
   ├─ pathutil.go            路径与环境变量处理（纯 Go，可跨平台测试）
   ├─ pathutil_test.go
   ├─ userchoice_hash.go     UserChoice 哈希算法（纯 Go，可在任意平台跑单元测试）
   ├─ userchoice_hash_test.go
   ├─ go.mod / go.sum
   ├─ browser.ico            图标源文件
   └─ rsrc_windows_amd64.syso  图标资源，编译时自动打进 exe
```

自己重新编译：

```
cd src
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui -s -w" -o ../setbrowser.exe .
```

跑单元测试（任意平台）：

```
cd src
go test -v
```

---

## 七、边界与注意

- 只写 `HKCU`，**只对当前登录用户生效**；换账户要再跑一次。
- **`setbrowser.exe` 不要移动或删除**：接管命令指向它的路径，移走会让链接打不开；
  需要换位置时，先在新位置重跑一次，或先 `-restore`。
- 接管的是“其他程序调用网页链接”这一步；直接在地址栏输入网址、或用浏览器自己的图标启动，不受影响。
- 首页只在浏览器**没开着**时开一次；浏览器一直开着的话，就不会出现首页标签。
  想每次点链接都开首页，配置 `"home_mode": "always"`；想彻底不开，`home_url` 设成 `"none"`。
- **360 安全卫士、电脑管家这类“浏览器保护”会锁回默认设置**，请先关闭。
- 只接管 `http`、`https`；`.html` 等本地文件仍按原样打开，不受影响。
- 若某个 `ProgId` 是应用包（`AppX` 开头），程序会跳过并在日志里说明。
- 系统大版本更新或某次浏览器更新后，若发现失效，重跑一次 `setbrowser.exe` 即可。
- 卸载/还原：`setbrowser.exe -restore`；`-install` 那条路可用 `-uninstall` 取消看护。
- 开机自启用 `setbrowser.exe -auto`（静默、不弹浏览器）；**别把无参数的 exe 直接丢进“启动”文件夹**，那样开机时会打开一次浏览器。
- 桌面快捷方式由程序自动创建并指向 `setbrowser.exe`；把 exe 换到别处后，重新运行一次即可刷新快捷方式。
- 清理桌面快捷方式**只删快捷方式、不删浏览器程序**；删除前都会备份到 `_removed_shortcuts\`，需要时手动取回。
- 桌面清理只在**开机运行时**执行一次，**双击运行不清理**；只处理桌面目录，不动开始菜单里的图标。
