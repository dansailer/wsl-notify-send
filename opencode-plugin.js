// wsl-notify-send plugin for OpenCode V2: shows a Windows toast when OpenCode
// needs your input or has finished a task, with the step it completed.
//
// Install with: notify-send --install-opencode-plugin   (writes ~/.config/opencode/plugins/wsl-notify-send.js)
// Requires notify-send (the wsl-notify-send wrapper) on the PATH of the OpenCode process.
//
// In Windows Terminal ($WT_SESSION is set) it also names the tab, for example
// "opencode · my-project [3f5f2596]", and asks notify-send to skip the toast
// while that tab is focused and to focus it when the toast is clicked.
// Set "terminal": { "title": false } in ~/.config/opencode/cli.json so OpenCode
// keeps that title. Environment variables:
//   WSL_NOTIFY_SEND_OPENCODE_TITLE            tab title template with {project} and {tag}; "off" leaves the title alone
//   WSL_NOTIFY_SEND_OPENCODE_SKIP_IF_FOCUSED  "0" always shows the toast
//   WSL_NOTIFY_SEND_OPENCODE_FOCUS_ON_CLICK   "0" makes clicks do nothing
import { spawn } from "node:child_process"
import { closeSync, openSync, writeSync } from "node:fs"
import { basename } from "node:path"

const APP_NAME = "opencode"
const DEFAULT_TITLE = "opencode · {project} [{tag}]"
const MAX_LINE = 160

const isOff = (value) => /^(0|false|no|off)$/i.test((value ?? "").trim())

// oneLine collapses whitespace, drops control characters and shortens text.
function oneLine(value) {
  const text = String(value ?? "")
    .replace(/[\u0000-\u001f\u007f-\u009f]+/g, " ")
    .replace(/\s+/g, " ")
    .trim()
  return text.length > MAX_LINE ? text.slice(0, MAX_LINE - 1) + "…" : text
}

// plainLine removes Markdown from one line: leading heading, quote and list
// markers, paired emphasis and inline code. Lone "*", "_" and "`" (as in
// snake_case or focus_windows.go) stay.
function plainLine(line) {
  return line
    .replace(/^[\s#>*_\-=+]*$/, "") // blank lines and rules such as ---
    .replace(/^(?:\s*(?:#{1,6}|>|[-*+]|\d+[.)])(?:\s+|$))+/, "")
    .replace(/`([^`]+)`/g, "$1")
    .replace(/(\*\*|__)(?=\S)(.+?)(?<=\S)\1/g, "$2")
    .replace(/(^|[^\w*])([*_])(?=\S)(.+?)(?<=\S)\2(?![\w*])/g, "$1$3")
    .trim()
}

// firstLine returns the first non-empty line of a reply, without Markdown markers.
function firstLine(text) {
  return oneLine(String(text ?? "").split("\n").map(plainLine).find(Boolean))
}

// escapeBody protects backslashes, because notify-send reads backslash
// escapes such as \n in the body (as libnotify does).
const escapeBody = (text) => String(text ?? "").replaceAll("\\", "\\\\")

// MAX_SESSIONS bounds the per-session state kept by a long-running server.
const MAX_SESSIONS = 200

// terminalSetup works out the Windows Terminal tab title and the text that
// identifies the tab. Outside Windows Terminal both are empty.
function terminalSetup(env, project) {
  const tag = (env.WT_SESSION ?? "").replace(/[^0-9a-f]/gi, "").slice(0, 8).toLowerCase()
  if (tag.length !== 8) return { inTerminal: false, title: "", match: "" }
  const template = env.WSL_NOTIFY_SEND_OPENCODE_TITLE ?? DEFAULT_TITLE
  if (!template.trim() || isOff(template)) return { inTerminal: true, title: "", match: "" }
  const title = oneLine(template.replaceAll("{project}", project).replaceAll("{tag}", tag))
  return { inTerminal: true, title, match: template.includes("{tag}") ? tag : title }
}

// setTerminalTitle sets the tab title with OSC 2. Without a terminal it does nothing.
function setTerminalTitle(title) {
  if (!title) return
  try {
    const fd = openSync("/dev/tty", "w")
    try {
      writeSync(fd, "\x1b]2;" + title + "\x07")
    } finally {
      closeSync(fd)
    }
  } catch {}
}

// describeTool names a finished tool call, for example "bash: Run unit tests".
function describeTool(name, input) {
  input = input ?? {}
  if (name === "todowrite" && Array.isArray(input.todos)) {
    const done = input.todos.filter((t) => t?.status === "completed").at(-1)
    if (done?.content) return "Completed: " + oneLine(done.content)
  }
  const detail = input.description ?? input.command ?? input.filePath ?? input.path ?? input.pattern ?? input.url ?? input.query
  return oneLine(typeof detail === "string" && detail.trim() ? name + ": " + detail : name)
}

export default {
  id: "wsl-notify-send",
  setup(ctx) {
    const env = process.env
    const directory = ctx.location?.directory
    const project = basename(ctx.location?.project?.directory ?? directory ?? process.cwd())
    const terminal = terminalSetup(env, project)

    function notify(summary, body, urgency = "normal") {
      const args = ["--app-name", APP_NAME, "--urgency", urgency]
      if (terminal.inTerminal) {
        if (!isOff(env.WSL_NOTIFY_SEND_OPENCODE_SKIP_IF_FOCUSED)) args.push("--skip-if-focused")
        if (!isOff(env.WSL_NOTIFY_SEND_OPENCODE_FOCUS_ON_CLICK)) args.push("--focus-on-click")
        if (terminal.match) args.push("--match-title", terminal.match)
      }
      args.push("--", oneLine(summary), escapeBody(body))
      try {
        const child = spawn("notify-send", args, { stdio: "ignore", detached: true })
        // A missing notify-send must never break OpenCode.
        child.on("error", () => {})
        child.unref()
      } catch {}
    }

    // Per session: title, whether it is a subagent (child) session, whether
    // a task is running, and what that task did last. The oldest idle
    // sessions are forgotten once there are more than MAX_SESSIONS.
    const sessions = new Map()
    const session = (id) => {
      let s = sessions.get(id)
      if (s) return s
      sessions.set(id, (s = { title: "", child: false, busy: false, reply: "", step: "", tools: new Map() }))
      for (const [old, state] of sessions) {
        if (sessions.size <= MAX_SESSIONS) break
        if (!state.busy && old !== id) sessions.delete(old)
      }
      return s
    }
    const heading = (s, verb) => "OpenCode " + verb + (s.title ? ": " + s.title : project ? ": " + project : "")

    setTerminalTitle(terminal.title)

    const controller = new AbortController()
    void (async () => {
      const events = ctx.event.subscribe({
        types: [
          "permission.asked",
          "form.created",
          "session.created",
          "session.renamed",
          "session.deleted",
          "session.execution.started",
          "session.execution.succeeded",
          "session.execution.failed",
          "session.execution.interrupted",
          "session.text.ended",
          "session.tool.input.started",
          "session.tool.called",
          "session.tool.success",
        ],
        signal: controller.signal,
      })
      for await (const event of events) {
        // One malformed event must not end the subscription.
        try {
          handle(event)
        } catch {}
      }
    })().catch(() => {})

    function handle(event) {
      // The stream covers the whole server; ignore events from other projects.
      if (event.location?.directory && directory && event.location.directory !== directory) return
      const data = event.data ?? {}
      const s = data.sessionID ? session(data.sessionID) : undefined
      if (!s && event.type.startsWith("session.")) return
      // Sessions created before the plugin loaded are recognised as
      // subagents by any later event that names their parent.
      if (s && data.parentID) s.child = true
      switch (event.type) {
        case "permission.asked":
          notify("OpenCode needs permission", oneLine(data.message || [data.action, (data.resources ?? []).join(", ")].filter(Boolean).join(": ")), "critical")
          break
        case "form.created":
          notify("OpenCode needs your input", oneLine(data.form?.title || data.form?.fields?.[0]?.title || "A question is waiting for your answer"), "critical")
          break
        case "session.created":
          s.title = oneLine(data.title)
          s.child = Boolean(data.parentID)
          break
        case "session.renamed":
          s.title = oneLine(data.title)
          break
        case "session.deleted":
          sessions.delete(data.sessionID)
          break
        case "session.execution.started":
          Object.assign(s, { busy: true, reply: "", step: "", tools: new Map() })
          setTerminalTitle(terminal.title)
          break
        case "session.text.ended":
          if (s.busy && firstLine(data.text)) s.reply = firstLine(data.text)
          break
        case "session.tool.input.started":
          if (s.busy) s.tools.set(data.id, { name: data.name })
          break
        case "session.tool.called": {
          const tool = s.tools.get(data.id)
          if (tool) tool.step = describeTool(tool.name, data.input)
          break
        }
        case "session.tool.success": {
          const tool = s.tools.get(data.id)
          if (tool) s.step = tool.step ?? tool.name
          s.tools.delete(data.id)
          break
        }
        case "session.execution.succeeded":
          if (s.busy && !s.child) {
            const body = [s.reply, s.step && s.step !== s.reply ? "Last step: " + s.step : ""].filter(Boolean).join("\n")
            notify(heading(s, "finished"), body || "Task finished")
          }
          Object.assign(s, { busy: false, tools: new Map() })
          break
        case "session.execution.failed":
          if (s.busy && !s.child) notify(heading(s, "failed"), oneLine(data.error?.message) || "Task failed", "critical")
          Object.assign(s, { busy: false, tools: new Map() })
          break
        case "session.execution.interrupted":
          // Stopped by the user or by OpenCode itself; nothing to report.
          Object.assign(s, { busy: false, tools: new Map() })
          break
      }
    }

    return () => controller.abort()
  },
}
