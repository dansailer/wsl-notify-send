// Simulates an OpenCode session in the current Windows Terminal tab: loads the
// bundled OpenCode plugin (V2 or v1) with fake OpenCode events and lets it
// call the freshly built notify-send, exactly as OpenCode would. Run it with
// mise run test-opencode from a WSL tab in Windows Terminal, then switch to
// another tab or application before the delay ends and click the toast.
//
// Unlike the unit tests (tests/opencode-plugin*.test.mjs), this talks to the
// real terminal and the real Windows backend, so it must not run under setsid.
import { existsSync } from "node:fs"
import { basename, dirname, join } from "node:path"
import { fileURLToPath } from "node:url"
import { parseArgs } from "node:util"
import { setTimeout as sleep } from "node:timers/promises"

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const { values: opts } = parseArgs({
  options: {
    plugin: { type: "string", default: "v2" },
    event: { type: "string", default: "finished" },
    delay: { type: "string", default: "5" },
  },
})
const plugins = ["v2", "v1"]
const events = ["finished", "failed", "permission", "question"]
const delay = Number(opts.delay)
if (!plugins.includes(opts.plugin) || !events.includes(opts.event) || !Number.isFinite(delay) || delay < 0) {
  console.error(`usage: simulate-opencode.mjs [--plugin ${plugins.join("|")}] [--event ${events.join("|")}] [--delay SECONDS]`)
  process.exit(2)
}

// The plugin runs "notify-send" from PATH; use the binaries in the repository
// so the simulation always exercises the current build.
for (const file of ["notify-send", "notify-send.exe"]) {
  if (!existsSync(join(root, file))) {
    console.error(`${file} is missing; build with mise run build-linux and mise run build-windows`)
    process.exit(1)
  }
}
process.env.PATH = root + ":" + process.env.PATH
process.env.WSL_NOTIFY_SEND_EXE = join(root, "notify-send.exe")

const tag = (process.env.WT_SESSION ?? "").replace(/[^0-9a-f]/gi, "").slice(0, 8).toLowerCase()
if (tag.length === 8) {
  console.log(`Windows Terminal tab tag: ${tag}. The plugin titles this tab and passes --skip-if-focused --focus-on-click --match-title ${tag}.`)
} else {
  console.log("WT_SESSION is not set: not in Windows Terminal, so the toast has no tab matching, focus check or click-to-focus.")
}

const directory = process.cwd()
const sid = "ses_simulated"
const title = "Simulated OpenCode task"

// Fake events in each plugin's format, for the chosen scenario.
const v2Events = {
  finished: [
    ["session.created", { title }],
    ["session.execution.started", {}],
    ["session.tool.input.started", { id: "tool_1", name: "bash" }],
    ["session.tool.called", { id: "tool_1", input: { command: "npm test", description: "Run unit tests" } }],
    ["session.tool.success", { id: "tool_1" }],
    ["session.text.ended", { text: "## Simulated reply: all **tests** pass in `focus_windows.go`" }],
    ["session.execution.succeeded", {}],
  ],
  failed: [
    ["session.created", { title }],
    ["session.execution.started", {}],
    ["session.execution.failed", { error: { message: "Simulated provider error" } }],
  ],
  permission: [["permission.asked", { action: "bash", resources: ["npm test"] }]],
  question: [["form.created", { form: { id: "frm_simulated", sessionID: sid, title: "Simulated question: which database?" } }]],
}
const assistant = (extra = {}) => ["message.updated", { info: { id: "msg_simulated", sessionID: sid, role: "assistant", ...extra } }]
const part = (p) => ["message.part.updated", { part: { id: "prt_" + p.type, sessionID: sid, messageID: "msg_simulated", ...p } }]
const v1Events = {
  finished: [
    ["session.created", { info: { id: sid, title } }],
    ["session.status", { status: { type: "busy" } }],
    assistant(),
    part({ type: "tool", tool: "bash", state: { status: "completed", input: { command: "npm test" }, title: "Run unit tests" } }),
    part({ type: "text", text: "## Simulated reply: all **tests** pass in `focus_windows.go`" }),
    assistant({ time: { completed: Date.now() }, finish: "stop" }),
    ["session.status", { status: { type: "idle" } }],
  ],
  failed: [
    ["session.created", { info: { id: sid, title } }],
    ["session.status", { status: { type: "busy" } }],
    assistant({ error: { name: "APIError", data: { message: "Simulated provider error" } } }),
    ["session.status", { status: { type: "idle" } }],
  ],
  permission: [["permission.asked", { id: "per_simulated", permission: "bash", patterns: ["npm test"] }]],
  question: [["question.asked", { id: "que_simulated", questions: [{ question: "Simulated question: which database?" }] }]],
}

async function countdown() {
  console.log(`Switch to another tab or application now; OpenCode "${opts.event}" fires in ${delay} s (${basename(directory)}, ${opts.plugin} plugin).`)
  for (let left = delay; left > 0; left--) {
    process.stdout.write(`\r${left} s `)
    await sleep(1000)
  }
  process.stdout.write("\r")
}

if (opts.plugin === "v2") {
  const plugin = (await import(join(root, "opencode-plugin.js"))).default
  let done
  const finished = new Promise((resolve) => (done = resolve))
  const ctx = {
    location: { directory, project: { directory } },
    event: {
      async *subscribe() {
        await countdown()
        for (const [type, data] of v2Events[opts.event]) yield { type, data: { sessionID: sid, ...data } }
        done()
      },
    },
  }
  const cleanup = plugin.setup(ctx)
  await finished
  cleanup()
} else {
  const { WslNotifySend } = await import(join(root, "opencode-plugin-v1.js"))
  const hooks = await WslNotifySend({ directory, worktree: directory })
  await countdown()
  for (const [type, properties] of v1Events[opts.event]) await hooks.event({ event: { type, properties: { sessionID: sid, ...properties } } })
}

// The plugin starts notify-send detached; give it a moment before exiting.
await sleep(500)
console.log("Event sent. If this tab was focused, the toast was skipped; otherwise click it to come back here.")
