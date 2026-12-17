// Tests for opencode-plugin-v1.js with fake OpenCode v1 events and a fake
// notify-send on PATH. Run with: mise run test-plugin (which detaches the
// tests from the terminal, so the plugin cannot retitle your tab).
import assert from "node:assert/strict"
import { chmodSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"
import { after, beforeEach, test } from "node:test"
import { setTimeout as sleep } from "node:timers/promises"

const module = await import("../opencode-plugin-v1.js")
const plugin = module.WslNotifySend
const pluginV1Source = readFileSync(new URL("../opencode-plugin-v1.js", import.meta.url), "utf8")
const pluginV2Source = readFileSync(new URL("../opencode-plugin.js", import.meta.url), "utf8")
const WT = "3f5f2596-1a2b-4c3d-9e8f-001122334455"
const dir = mkdtempSync(join(tmpdir(), "opencode-plugin-v1-test-"))
const calls = join(dir, "calls")
const bin = join(dir, "bin")
const originalPath = process.env.PATH

mkdirSync(calls)
mkdirSync(bin)
writeFileSync(join(bin, "notify-send"), '#!/bin/sh\nf=$(mktemp "$CALLS/call.XXXXXX")\nprintf "%s\\0" "$@" > "$f"\n')
chmodSync(join(bin, "notify-send"), 0o755)

after(() => rmSync(dir, { recursive: true, force: true }))
beforeEach(() => {
  for (const name of Object.keys(process.env)) if (name.startsWith("WSL_NOTIFY_SEND_") || name === "WT_SESSION") delete process.env[name]
  Object.assign(process.env, { PATH: bin + ":" + originalPath, CALLS: calls })
  for (const f of readdirSync(calls)) rmSync(join(calls, f))
})

// run feeds v1 events ({ type, properties }) to a fresh plugin instance.
async function run(events, { expect = 1, input = { directory: "/work/my-project", worktree: "/work/my-project" } } = {}) {
  const hooks = await plugin(input)
  for (const event of events) await hooks.event({ event })
  const deadline = Date.now() + 3000
  while (readdirSync(calls).length < expect && Date.now() < deadline) await sleep(20)
  if (expect === 0) await sleep(300)
  await sleep(50)
  return readdirSync(calls)
    .sort()
    .map((f) => readFileSync(join(calls, f), "utf8").split("\0").slice(0, -1))
}

const sid = "ses_1"
const ev = (type, properties = {}) => ({ id: "evt", type, properties: { sessionID: sid, ...properties } })
const busy = ev("session.status", { status: { type: "busy" } })
const idle = ev("session.status", { status: { type: "idle" } })
const assistant = (extra = {}) => ev("message.updated", { info: { id: "msg_a", sessionID: sid, role: "assistant", ...extra } })
const tool = (name, state) => ev("message.part.updated", { part: { id: "prt_t", sessionID: sid, messageID: "msg_a", type: "tool", tool: name, state } })
const text = (value, extra = {}) => ev("message.part.updated", { part: { id: "prt_x", sessionID: sid, messageID: "msg_a", type: "text", text: value, ...extra } })
const split = (args) => {
  const i = args.indexOf("--")
  return { options: args.slice(0, i), summary: args[i + 1], body: args[i + 2] }
}
const plain = ["--app-name", "opencode", "--urgency", "critical"]

test("plugin module shape follows the OpenCode v1 plugin API", async () => {
  assert.equal(typeof plugin, "function")
  assert.equal(module.WslNotifySend, plugin)
  assert.equal(module.default, undefined)
  assert.deepEqual(Object.keys(module), ["WslNotifySend"])
  const hooks = await plugin({ directory: "/work/my-project" })
  assert.equal(typeof hooks.event, "function")
  assert.equal(typeof (await plugin()), "object") // missing input never throws
})

test("shared text and terminal helpers stay in sync with the v2 plugin", () => {
  const helpers = (source) => source.slice(source.indexOf("// oneLine collapses"), source.indexOf("// terminalSetup works out")).trim()
  assert.ok(helpers(pluginV1Source).length > 0)
  assert.equal(helpers(pluginV1Source), helpers(pluginV2Source))
})

test("permission request in Windows Terminal uses tab matching, skip-if-focused and click-to-focus", async () => {
  process.env.WT_SESSION = WT
  const [args] = await run([ev("permission.asked", { id: "per_1", permission: "bash", patterns: ["npm test"] })])
  const { options, summary, body } = split(args)
  assert.deepEqual(options, ["--app-name", "opencode", "--urgency", "critical", "--skip-if-focused", "--focus-on-click", "--match-title", "3f5f2596"])
  assert.equal(summary, "OpenCode needs permission")
  assert.equal(body, "bash: npm test")
})

test("legacy permission.updated is treated as a permission request", async () => {
  const [args] = await run([ev("permission.updated", { permission: "edit", pattern: "a.go" })])
  assert.equal(split(args).body, "edit: a.go")
})

test("legacy permission title is used when permission type is absent", async () => {
  const [args] = await run([ev("permission.updated", { title: "Confirm repository access", patterns: [] })])
  assert.equal(split(args).body, "Confirm repository access")
})

test("question reports its text", async () => {
  const [args] = await run([ev("question.asked", { id: "que_1", questions: [{ question: "Which database?", header: "DB", options: [] }] })])
  assert.equal(split(args).summary, "OpenCode needs your input")
  assert.equal(split(args).body, "Which database?")
})

test("outside Windows Terminal no terminal options are passed", async () => {
  const [args] = await run([ev("permission.asked", { permission: "bash", patterns: [] })])
  assert.deepEqual(split(args).options, plain)
})

test("a malformed WT_SESSION counts as no Windows Terminal", async () => {
  process.env.WT_SESSION = "xyz"
  const [args] = await run([ev("permission.asked", { permission: "bash", patterns: [] })])
  assert.deepEqual(split(args).options, plain)
})

test("finished task reports the reply and the last completed step", async () => {
  const [args] = await run([
    ev("session.created", { info: { id: sid, title: "Fix login bug" } }),
    busy,
    assistant(),
    tool("bash", { status: "running", input: { command: "npm test" } }),
    tool("bash", { status: "completed", input: { command: "npm test", description: "Run unit tests" }, title: "Run unit tests", output: "ok" }),
    text("## Fixed the **login** redirect\n\nDetails follow."),
    idle,
    ev("session.idle"),
  ])
  const { options, summary, body } = split(args)
  assert.deepEqual(options, ["--app-name", "opencode", "--urgency", "normal"])
  assert.equal(summary, "OpenCode finished: Fix login bug")
  assert.equal(body, "Fixed the login redirect\nLast step: bash: Run unit tests")
})

test("reply cleanup preserves identifiers and escapes body backslashes", async () => {
  const cases = [
    ["## Updated focus_windows.go and `snake_case_name`", "Updated focus_windows.go and snake_case_name"],
    ["- **Done:** _all_ tests pass, 2*3=6", "Done: all tests pass, 2*3=6"],
    [String.raw`Fixed src\new\tab.go`, String.raw`Fixed src\\new\\tab.go`],
  ]
  for (const [reply, expected] of cases) {
    for (const f of readdirSync(calls)) rmSync(join(calls, f))
    const [args] = await run([busy, assistant(), text(reply), idle])
    assert.equal(split(args).body, expected, reply)
  }
})

test("session state handles more than MAX_SESSIONS without losing active work", async () => {
  const events = [busy, assistant(), text("Task survived session cleanup")]
  for (let i = 0; i < 500; i++) {
    events.push({ type: "session.created", properties: { info: { id: "ses_idle_" + i, title: "idle" } } })
  }
  events.push(idle)
  const [args] = await run(events)
  assert.equal(split(args).body, "Task survived session cleanup")
})

test("assistant message IDs are capped while the latest reply is retained", async () => {
  const events = [busy]
  for (let i = 0; i < 500; i++) {
    const messageID = "msg_" + i
    events.push(assistant({ id: messageID }), text("Reply " + i, { messageID }))
  }
  events.push(idle)
  const [args] = await run(events)
  assert.equal(split(args).body, "Reply 499")
})

test("busy sessions cannot grow the session map past MAX_SESSIONS", async () => {
  const events = [busy, assistant(), text("Tracked session")]
  for (let i = 0; i < 199; i++) {
    events.push(ev("session.status", { sessionID: "ses_busy_" + i, status: { type: "busy" } }))
  }
  const overflow = "ses_overflow"
  events.push(
    ev("session.status", { sessionID: overflow, status: { type: "busy" } }),
    ev("message.updated", { info: { id: "msg_overflow", sessionID: overflow, role: "assistant" } }),
    ev("message.part.updated", { part: { id: "part_overflow", sessionID: overflow, messageID: "msg_overflow", type: "text", text: "Must not be tracked" } }),
    ev("session.status", { sessionID: overflow, status: { type: "idle" } }),
    idle,
  )
  const calls = await run(events)
  assert.equal(calls.length, 1)
  assert.equal(split(calls[0]).body, "Tracked session")
})

test("sessions busy for more than 6 hours are evicted to make room", async () => {
  const realNow = Date.now
  let now = realNow()
  Date.now = () => now
  try {
    const events = []
    for (let i = 0; i < 200; i++) events.push(ev("session.status", { sessionID: "ses_stuck_" + i, status: { type: "busy" } }))
    const hooks = await plugin({ directory: "/work/my-project" })
    for (const event of events) await hooks.event({ event })
    now += 6 * 60 * 60 * 1000 + 1
    for (const event of [busy, assistant(), text("Room was made"), idle]) await hooks.event({ event })
    const deadline = realNow() + 3000
    while (readdirSync(calls).length < 1 && realNow() < deadline) await sleep(20)
    await sleep(50)
    const out = readdirSync(calls).map((f) => readFileSync(join(calls, f), "utf8").split("\0").slice(0, -1))
    assert.equal(out.length, 1)
    assert.equal(split(out[0]).body, "Room was made")
  } finally {
    Date.now = realNow
  }
})

test("an assistant message seen just before the busy status still provides the reply", async () => {
  const [args] = await run([assistant(), busy, text("Reply despite ordering"), idle])
  assert.equal(split(args).body, "Reply despite ordering")
})

test("finished task reports the last completed todo and falls back to the project name", async () => {
  const [args] = await run([
    ev("session.updated", { info: { id: sid, title: "New session - 2026-12-17T10:00:00.000Z" } }),
    busy,
    ev("todo.updated", { todos: [{ content: "Write docs", status: "completed" }, { content: "Release", status: "pending" }] }),
    ev("session.idle"),
  ])
  assert.equal(split(args).summary, "OpenCode finished: my-project")
  assert.equal(split(args).body, "Last step: Completed: Write docs")
})

test("user text is not reported as the reply", async () => {
  const [args] = await run([
    busy,
    ev("message.updated", { info: { id: "msg_u", sessionID: sid, role: "user" } }),
    ev("message.part.updated", { part: { sessionID: sid, messageID: "msg_u", type: "text", text: "please fix it" } }),
    idle,
  ])
  assert.equal(split(args).body, "Task finished")
})

test("failed task is critical and carries the error", async () => {
  const [args] = await run([
    busy,
    ev("session.error", { error: { name: "APIError", data: { message: "rate limited" } } }),
    assistant({ error: { name: "APIError", data: { message: "rate limited" } } }),
    idle,
  ])
  assert.equal(split(args).summary, "OpenCode failed: my-project")
  assert.equal(split(args).body, "rate limited")
  assert.ok(args.includes("critical"))
})

test("a recovered error does not turn a finished task into a failure", async () => {
  const [args] = await run([busy, ev("session.error", { error: { name: "UnknownError", data: { message: "Read tool failed" } } }), assistant({ time: { completed: 1 }, finish: "stop" }), idle])
  assert.equal(split(args).summary, "OpenCode failed: my-project".replace("failed", "finished"))
})

test("no toast for aborts, child sessions, idle without work, retries or unknown events", async () => {
  const calls = await run(
    [
      idle,
      busy,
      ev("session.error", { error: { name: "MessageAbortedError", data: { message: "Aborted" } } }),
      idle,
      { type: "session.created", properties: { info: { id: "ses_child", parentID: sid, title: "child" } } },
      { type: "session.status", properties: { sessionID: "ses_child", status: { type: "busy" } } },
      { type: "session.status", properties: { sessionID: "ses_child", status: { type: "idle" } } },
      busy,
      ev("session.status", { status: { type: "retry", attempt: 1, message: "x" } }),
      { type: "file.edited", properties: {} },
      {},
    ],
    { expect: 0 },
  )
  assert.deepEqual(calls, [])
})

test("environment opt-outs", async () => {
  process.env.WT_SESSION = WT
  process.env.WSL_NOTIFY_SEND_OPENCODE_SKIP_IF_FOCUSED = "0"
  process.env.WSL_NOTIFY_SEND_OPENCODE_FOCUS_ON_CLICK = "off"
  let [args] = await run([ev("permission.asked", { permission: "bash", patterns: [] })])
  assert.deepEqual(split(args).options, [...plain, "--match-title", "3f5f2596"])

  for (const f of readdirSync(calls)) rmSync(join(calls, f))
  delete process.env.WSL_NOTIFY_SEND_OPENCODE_SKIP_IF_FOCUSED
  delete process.env.WSL_NOTIFY_SEND_OPENCODE_FOCUS_ON_CLICK
  process.env.WSL_NOTIFY_SEND_OPENCODE_TITLE = "off"
  ;[args] = await run([ev("permission.asked", { permission: "bash", patterns: [] })])
  assert.deepEqual(split(args).options, [...plain, "--skip-if-focused", "--focus-on-click"])

  for (const f of readdirSync(calls)) rmSync(join(calls, f))
  process.env.WSL_NOTIFY_SEND_OPENCODE_TITLE = "OC {project}"
  ;[args] = await run([ev("permission.asked", { permission: "bash", patterns: [] })])
  assert.deepEqual(split(args).options.slice(-2), ["--match-title", "OC my-project"])
})

test("a missing notify-send never throws", async () => {
  process.env.PATH = join(dir, "empty")
  const calls = await run([ev("permission.asked", { permission: "bash", patterns: [] })], { expect: 0 })
  assert.deepEqual(calls, [])
})
