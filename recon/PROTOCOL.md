# 教务系统接口与协议侦察记录

观察时间：2026-12-24 11:48–11:54（Asia/Shanghai）

## 基础信息

- 域名：`jwxt.gdufe.edu.cn`
- 本轮实际访问：`http://202.116.48.83`
- 上下文：`/jsxsd`
- 选课批次参数：`jx0502zbid=2D46B2F1EB5343FF8D0F9BFA7BBD64AD`
- 认证：`JSESSIONID` Cookie
- 页面编码：UTF-8
- 课程列表：DataTables 服务端分页，每页 15 条

## 登录

### 页面

`GET /jsxsd/xsxk/xsxk_index?jx0502zbid=...`

未登录时显示登录表单：

- `POST /jsxsd/xk/LoginToXkLdap`
- 字段：`USERNAME`、`PASSWORD`、`RANDOMCODE`
- 验证码：`GET /jsxsd/verifycode.servlet`
- 成功跳转：`/jsxsd/framework/xsMain.jsp`

## 选课主页

`GET /jsxsd/xsxk/xsxk_index?jx0502zbid=...`

页面链接：

| 功能 | 路径 |
| --- | --- |
| 选课学分情况 | `/jsxsd/xsxk/xsxk_tzsm` |
| 学科基础课、专业必修课 | `/jsxsd/xsxkkc/comeInBxxk` |
| 专业选修课 | `/jsxsd/xsxkkc/comeInXxxk` |
| 通识课 | `/jsxsd/xsxkkc/comeInGgxxkxk` |
| 专业内跨年级课 | `/jsxsd/xsxkkc/comeInKnjxk` |
| 专业内计划课 | `/jsxsd/xsxkkc/comeInBxqjhxk` |
| 选课课表 | `/jsxsd/xsxkjg/xsxkkb` |
| 选课结果及退选 | `/jsxsd/xsxkjg/comeXkjglb` |
| 退课日志 | `/jsxsd/xsxkjg/getTkrzList` |

## 课程列表接口

所有列表接口均为 `POST`，请求体为 DataTables 参数：

```text
sEcho=1
iDisplayStart=0
iDisplayLength=15
```

### 学科基础课、专业必修课

```text
POST /jsxsd/xsxkkc/xsxkBxxk
```

### 专业选修课

```text
POST /jsxsd/xsxkkc/xsxkXxxk
```

### 通识课

```text
POST /jsxsd/xsxkkc/xsxkGgxxkxk?kcxx=&skls=&skxq=&skjc=&sfym=false&sfct=false&szjylb=undefined&xq=&szkclb=
```

查询参数：

- `kcxx`：课程名，双重 URL 编码
- `skls`：教师
- `skxq`：星期
- `skjc`：节次
- `sfym`：过滤已满
- `sfct`：过滤冲突
- `szjylb`：课程模块
- `xq`：校区
- `szkclb`：课程类别

### 专业内计划课

```text
POST /jsxsd/xsxkkc/xsxkBxqjhxk?kcxx=&skls=&skxq=&skjc=&sfym=false&sfct=false
```

### 专业内跨年级课

```text
POST /jsxsd/xsxkkc/xsxkKnjxk?kcxx=&skls=&skxq=&skjc=&sfym=false&sfct=false
```

### 响应结构

```json
{
  "sEcho": "1",
  "iTotalRecords": 187,
  "aaData": [
    {
      "kch": "25100363",
      "kcmc": "数学建模",
      "xf": 3,
      "skls": "陈光辉,",
      "sksj": "1-16周 星期一 9-10节<br>1-16双周 星期二 3-4节",
      "skdd": "笃行楼(SJ2)220<br>笃行楼(SJ2)220",
      "xxrs": "100",
      "syrs": "72",
      "ctsm": "",
      "jx0404id": "202620272002449"
    }
  ]
}
```

关键字段：

- `jx0404id`：教学班 ID，提交与退选都使用它
- `sksj`：上课时间，`<br>` 分隔多个片段
- `syrs`：剩余量
- `ctsm`：与已选课程的冲突说明
- `sfYx`：是否已选

## 选课流程

页面函数调用顺序：

1. `xsxkFun(jx0404id)`：确认选择
2. `GET /jsxsd/xsxkkc/checkXq?jx0404id=...`：检查校区
3. `GET /jsxsd/xsxkkc/checkXscj?jx0404id=...`：检查成绩
4. 调用对应提交接口：

| 课程入口 | 提交接口 |
| --- | --- |
| 学科基础/专业必修 | `/jsxsd/xsxkkc/bxxkOper` |
| 专业选修 | `/jsxsd/xsxkkc/xxxkOper` |
| 通识课 | `/jsxsd/xsxkkc/ggxxkxkOper` |
| 专业内计划 | `/jsxsd/xsxkkc/bxqjhxkOper` |
| 专业内跨年级 | `/jsxsd/xsxkkc/knjxkOper` |

提交参数：

```text
jx0404id=<教学班ID>
xkzy=
trjf=
cxxdlx=1
```

成功响应：

```json
{"success": true}
```

失败响应：

```json
{"success": false, "message": "人数已满"}
```

## 退课

```text
GET /jsxsd/xsxkjg/xstkOper?jx0404id=<教学班ID>
```

成功响应：

```json
{"success": true}
```

页面随后刷新选课结果。

## 本轮真实导出

| 数据 | 文件 | 数量 |
| --- | --- | --- |
| 学科基础/专业必修 | `api/bxxk.json` | 187 |
| 专业选修 | `api/xxxk.json` | 15 |
| 通识课 | `api/ggxxkxk.json` | 462 |
| 专业内计划 | `api/bxqjhxk.json` | 0 |
| 专业内跨年级 | `api/knjxk.json` | 0 |
| 合并课程表 | `courses-all.csv` | 664 |
| 当前选课结果 | `pages/comeXkjglb-live.html` | 6 门 |
| 当前课表 | `pages/xsxkkb-live.html` | — |
| 选课规则 | `pages/xsxk_tzsm-live.html` | — |
| 选课主页 | `pages/xsxk_index-live.html` | — |
| 登录页 | `pages/login.html` | — |

## 本轮规则

- 选课时间：`12:30–次日 8:00`；12 月 30 日为 `12:30–16:30`
- 退课时间：`8:30–12:00`；12 月 24 日为 `10:00–12:00`
- 先选先得，开放跨年级选课
- 总学分上限 40，通识选修上限 4，体育课上限 2

## 低延迟结论

- `socl` 位于校园网，直连教务系统实测 4–6ms
- 服务器环境默认配置了 HTTP 代理，直连必须显式禁用
- Go `http.Transport` 设置 `Proxy: nil`，避免请求绕行 mihomo
