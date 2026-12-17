// Tests for opencode-plugin.js with a fake OpenCode event stream and a fake
// notify-send on PATH. Run with: mise run test-plugin (which detaches the
// tests from the terminal, so the plugin cannot retitle your tab).
import assert from "node:assert/strict"
import { chmodSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"
import { after, beforeEach, test } from "node:test"
import { setTimeout as sleep } from "node:timers/promises"

const plugin = (await import("../opencode-plugin.js")).default
const WT = "3f5f2596-1a2b-4c3d-9e8f-001122334455"
const dir = mkdtempSync(join(tmpdir(), "opencode-plugin-test-"))
const calls = join(dir, "calls")
const bin = join(dir, "bin")
const originalPath = process.env.PATH

mkdirSync(calls)
mkdirSync(bin)
writeFileSync(join(bin, "notify-send"), '#!/bin/sh\nf=$(mktemp "$CALLS/call.XXXXXX")\nprintf "%s\\0" "$@" > "$f"\n')
chmodSync(join(bin, "notify-send"), 0o755)

after(() => rmSync(dir, { recursive: true, force: true }))
// process.env is changed in place: child processes do not see a replaced object.
beforeEach(() => {
  for (const name of Object.keys(process.env)) if (name.startsWith("WSL_NOTIFY_SEND_") || name === "WT_SESSION") delete process.env[name]
  Object.assign(process.env, { PATH: bin + ":" + originalPath, CALLS: calls })
  for (const f of readdirSync(calls)) rmSync(join(calls, f))
})

// run feeds events to a fresh plugin instance and returns the notify-send calls.
async function run(events, { expect = 1, location = { directory: "/work/my-project", project: { directory: "/work/my-project" } } } = {}) {
  const ctx = {
    location,
    event: {
      async *subscribe({ types }) {
        for (const event of events) if (types.includes(event.type)) yield event
      },
    },
  }
  const cleanup = plugin.setup(ctx)
  const deadline = Date.now() + 3000
  while (readdirSync(calls).length < expect && Date.now() < deadline) await sleep(20)
  if (expect === 0) await sleep(300)
  cleanup()
  return readdirSync(calls).map((f) => readFileSync(join(calls, f), "utf8").split("\0").slice(0, -1))
}

const sid = "ses_1"
const ev = (type, data = {}) => ({ type, data: { sessionID: sid, ...data } })
const split = (args) => {
  const i = args.indexOf("--")
  return { options: args.slice(0, i), summary: args[i + 1], body: args[i + 2] }
}

test("plugin module shape", () => {
  assert.equal(plugin.id, "wsl-notify-send")
  assert.equal(typeof plugin.setup, "function")
})

test("permission request in Windows Terminal uses tab matching, skip-if-focused and click-to-focus", async () => {
  process.env.WT_SESSION = WT
  const [args] = await run([{ type: "permission.asked", data: { sessionID: sid, action: "bash", resources: ["npm test"] } }])
  const { options, summary, body } = split(args)
  assert.deepEqual(options, ["--app-name", "opencode", "--urgency", "critical", "--skip-if-focused", "--focus-on-click", "--match-title", "3f5f2596"])
  assert.equal(summary, "OpenCode needs permission")
  assert.equal(body, "bash: npm test")
})

test("outside Windows Terminal no terminal options are passed", async () => {
  const [args] = await run([ev("permission.asked", { action: "edit", resources: ["a.go"], message: "Edit a.go?" })])
  assert.deepEqual(split(args).options, ["--app-name", "opencode", "--urgency", "critical"])
  assert.equal(split(args).body, "Edit a.go?")
})

test("a malformed WT_SESSION counts as no Windows Terminal", async () => {
  process.env.WT_SESSION = "xyz"
  const [args] = await run([ev("permission.asked", { action: "bash", resources: [] })])
  assert.deepEqual(split(args).options, ["--app-name", "opencode", "--urgency", "critical"])
})

test("form reports its title", async () => {
  const [args] = await run([{ type: "form.created", data: { form: { id: "frm_1", sessionID: sid, title: "Pick a database", fields: [] } } }])
  assert.equal(split(args).summary, "OpenCode needs your input")
  assert.equal(split(args).body, "Pick a database")
})

test("finished task reports the reply and the last completed step", async () => {
  const [args] = await run([
    ev("session.created", { title: "Fix login bug" }),
    ev("session.execution.started"),
    ev("session.tool.input.started", { id: "t1", name: "bash" }),
    ev("session.tool.called", { id: "t1", input: { command: "npm test", description: "Run unit tests" } }),
    ev("session.tool.success", { id: "t1" }),
    ev("session.text.ended", { text: "## Fixed the **login** redirect\n\nDetails follow." }),
    ev("session.execution.succeeded"),
  ])
  const { options, summary, body } = split(args)
  assert.deepEqual(options, ["--app-name", "opencode", "--urgency", "normal"])
  assert.equal(summary, "OpenCode finished: Fix login bug")
  assert.equal(body, "Fixed the login redirect\nLast step: bash: Run unit tests")
})

test("Markdown removal keeps underscores, asterisks and backticks inside words", async () => {
  const cases = [
    ["Updated focus_windows.go and `snake_case_name`", "Updated focus_windows.go and snake_case_name"],
    ["- **Done:** _all_ tests pass, 2*3=6", "Done: all tests pass, 2*3=6"],
    ["---\n\n> 1. First __real__ line", "First real line"],
  ]
  for (const [text, want] of cases) {
    for (const f of readdirSync(calls)) rmSync(join(calls, f))
    const [args] = await run([ev("session.execution.started"), ev("session.text.ended", { text }), ev("session.execution.succeeded")])
    assert.equal(split(args).body, want, text)
  }
})

test("backslashes in the body are escaped for notify-send", async () => {
  const [args] = await run([
    ev("session.execution.started"),
    ev("session.text.ended", { text: String.raw`Fixed src\new\tab.go` }),
    ev("session.tool.input.started", { id: "t1", name: "read" }),
    ev("session.tool.called", { id: "t1", input: { filePath: String.raw`C:\temp\x` } }),
    ev("session.tool.success", { id: "t1" }),
    ev("session.execution.succeeded"),
  ])
  assert.equal(split(args).body, String.raw`Fixed src\\new\\tab.go` + "\nLast step: " + String.raw`read: C:\\temp\\x`)
})

test("malformed events are skipped without ending the subscription", async () => {
  const [args] = await run([
    { type: "session.created", data: { title: "no id" } },
    { type: "session.execution.started" },
    { type: "session.tool.called", data: { sessionID: sid, id: "t1", input: null } },
    { type: "permission.asked", data: { resources: "not an array" } },
    ev("session.execution.started"),
    ev("session.execution.succeeded"),
  ])
  assert.equal(split(args).body, "Task finished")
})

test("a session first seen with a parent is treated as a subagent", async () => {
  const calls = await run(
    [
      { type: "session.execution.started", data: { sessionID: "ses_old_child", parentID: sid } },
      { type: "session.execution.succeeded", data: { sessionID: "ses_old_child" } },
    ],
    { expect: 0 },
  )
  assert.deepEqual(calls, [])
})

test("session state stays bounded and running sessions are kept", async () => {
  const events = [ev("session.created", { title: "Long task" }), ev("session.execution.started")]
  for (let i = 0; i < 500; i++) events.push({ type: "session.created", data: { sessionID: "ses_x" + i, title: "x" } })
  events.push(ev("session.execution.succeeded"))
  const [args] = await run(events)
  assert.equal(split(args).summary, "OpenCode finished: Long task")
})

test("finished task without a reply reports the last completed todo", async () => {
  const [args] = await run([
    ev("session.execution.started"),
    ev("session.tool.input.started", { id: "t1", name: "todowrite" }),
    ev("session.tool.called", { id: "t1", input: { todos: [{ content: "Write docs", status: "completed" }, { content: "Release", status: "pending" }] } }),
    ev("session.tool.success", { id: "t1" }),
    ev("session.execution.succeeded"),
  ])
  assert.equal(split(args).summary, "OpenCode finished: my-project")
  assert.equal(split(args).body, "Last step: Completed: Write docs")
})

test("finished task with nothing specific falls back to a generic body", async () => {
  const [args] = await run([ev("session.execution.started"), ev("session.execution.succeeded")])
  assert.equal(split(args).body, "Task finished")
})

test("failed task is critical and carries the error", async () => {
  const [args] = await run([ev("session.execution.started"), ev("session.execution.failed", { error: { type: "provider", message: "rate limited" } })])
  assert.equal(split(args).summary, "OpenCode failed: my-project")
  assert.equal(split(args).body, "rate limited")
  assert.ok(args.includes("critical"))
})

test("no toast for interruptions, child sessions, unseen starts, tool calls or other projects", async () => {
  const calls = await run(
    [
      ev("session.execution.succeeded"),
      ev("session.execution.started"),
      ev("session.tool.input.started", { id: "t1", name: "bash" }),
      ev("session.tool.success", { id: "t1" }),
      ev("session.execution.interrupted", { reason: "user" }),
      { type: "session.created", data: { sessionID: "ses_child", parentID: sid } },
      { type: "session.execution.started", data: { sessionID: "ses_child" } },
      { type: "session.execution.succeeded", data: { sessionID: "ses_child" } },
      { type: "permission.asked", location: { directory: "/elsewhere" }, data: { sessionID: "x", action: "bash", resources: [] } },
    ],
    { expect: 0 },
  )
  assert.deepEqual(calls, [])
})

test("environment opt-outs", async () => {
  process.env.WT_SESSION = WT
  process.env.WSL_NOTIFY_SEND_OPENCODE_SKIP_IF_FOCUSED = "0"
  process.env.WSL_NOTIFY_SEND_OPENCODE_FOCUS_ON_CLICK = "off"
  let [args] = await run([ev("permission.asked", { action: "bash", resources: [] })])
  assert.deepEqual(split(args).options, ["--app-name", "opencode", "--urgency", "critical", "--match-title", "3f5f2596"])

  for (const f of readdirSync(calls)) rmSync(join(calls, f))
  delete process.env.WSL_NOTIFY_SEND_OPENCODE_SKIP_IF_FOCUSED
  delete process.env.WSL_NOTIFY_SEND_OPENCODE_FOCUS_ON_CLICK
  process.env.WSL_NOTIFY_SEND_OPENCODE_TITLE = "off"
  ;[args] = await run([ev("permission.asked", { action: "bash", resources: [] })])
  assert.deepEqual(split(args).options, ["--app-name", "opencode", "--urgency", "critical", "--skip-if-focused", "--focus-on-click"])

  for (const f of readdirSync(calls)) rmSync(join(calls, f))
  process.env.WSL_NOTIFY_SEND_OPENCODE_TITLE = "OC {project}"
  ;[args] = await run([ev("permission.asked", { action: "bash", resources: [] })])
  assert.deepEqual(split(args).options.slice(-2), ["--match-title", "OC my-project"])
})

test("a missing notify-send never throws", async () => {
  process.env.PATH = join(dir, "empty")
  const calls = await run([ev("permission.asked", { action: "bash", resources: [] })], { expect: 0 })
  assert.deepEqual(calls, [])
})
