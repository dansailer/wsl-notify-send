// wsl-notify-send plugin for OpenCode v1: shows a Windows toast when OpenCode
// needs your input or has finished a task, with the step it completed.
//
// Install with: notify-send --install-opencode-v1-plugin   (writes ~/.config/opencode/plugin/wsl-notify-send.js)
// Requires notify-send (the wsl-notify-send wrapper) on the PATH of the OpenCode process.
//
// In Windows Terminal ($WT_SESSION is set) it also names the tab, for example
// "opencode · my-project [3f5f2596]", and asks notify-send to skip the toast
// while that tab is focused and to focus it when the toast is clicked.
// OpenCode v1 sets the tab title itself by default. Turn that off with
// OPENCODE_DISABLE_TERMINAL_TITLE=1 or the "Disable terminal title" command,
// so OpenCode keeps the plugin's title. Environment variables:
//   WSL_NOTIFY_SEND_OPENCODE_TITLE            tab title template with {project} and {tag}; "off" leaves the title alone
//   WSL_NOTIFY_SEND_OPENCODE_SKIP_IF_FOCUSED  "0" always shows the toast
//   WSL_NOTIFY_SEND_OPENCODE_FOCUS_ON_CLICK   "0" makes clicks do nothing
import { spawn } from "node:child_process"
import { closeSync, openSync, writeSync } from "node:fs"
import { basename } from "node:path"

const APP_NAME = "opencode"
const DEFAULT_TITLE = "opencode · {project} [{tag}]"
const MAX_LINE = 160
// OpenCode's placeholder titles, for example "New session - 2026-12-17T10:00:00.000Z".
const DEFAULT_SESSION_TITLE = /^(New|Child) session - \d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/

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
function describeTool(name, state) {
  const input = state.input ?? {}
  if (name === "todowrite" && Array.isArray(input.todos)) {
    const done = input.todos.filter((t) => t?.status === "completed").at(-1)
    if (done?.content) return "Completed: " + oneLine(done.content)
  }
  const detail = state.title || input.description || input.command || input.filePath || input.path || input.pattern || input.url || input.query
  return oneLine(typeof detail === "string" && detail.trim() ? name + ": " + detail : name)
}

// errorMessage reads the message of a session error ({ name, data: { message } }).
function errorMessage(error) {
  return oneLine(error?.data?.message ?? error?.message ?? error?.name)
}

export const WslNotifySend = async ({ directory, worktree } = {}) => {
  const env = process.env
  const project = basename(directory || worktree || process.cwd())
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

  // Per session: title, whether it is a subagent (child) session, whether a
  // task is running, what that task did last, and whether it failed or was aborted.
  // Idle sessions are evicted first, then sessions that have been busy for
  // longer than STALE_BUSY_MS (most likely a missed idle event). When every
  // slot is still taken, new sessions are left untracked rather than letting
  // the map grow without a bound.
  // These limits live here rather than next to MAX_SESSIONS because the
  // helpers above MAX_SESSIONS must stay identical to the V2 plugin.
  const MAX_ASSISTANT_MESSAGES = 32
  const STALE_BUSY_MS = 6 * 60 * 60 * 1000
  const sessions = new Map()
  const session = (id) => {
    if (!id) return
    let s = sessions.get(id)
    if (s) return s
    if (sessions.size >= MAX_SESSIONS) {
      for (const [old, state] of sessions) {
        if (!state.busy) sessions.delete(old)
        if (sessions.size < MAX_SESSIONS) break
      }
      const now = Date.now()
      for (const [old, state] of sessions) {
        if (sessions.size < MAX_SESSIONS) break
        if (now - state.busySince > STALE_BUSY_MS) sessions.delete(old)
      }
      if (sessions.size >= MAX_SESSIONS) return
    }
    sessions.set(id, (s = { title: "", child: false, busy: false, reply: "", step: "", error: "", aborted: false, failed: false, busySince: 0, assistants: new Set() }))
    return s
  }
  const remember = (info) => {
    if (!info?.id) return
    const s = session(info.id)
    if (!s) return
    s.title = info.title && !DEFAULT_SESSION_TITLE.test(info.title) ? oneLine(info.title) : ""
    s.child = Boolean(info.parentID)
  }
  const heading = (s, verb) => "OpenCode " + verb + (s.title ? ": " + s.title : project ? ": " + project : "")

  function start(s) {
    if (!s) return
    // Assistant message IDs are kept: message.updated may arrive just before
    // the busy status. finish clears them, and they are capped anyway.
    if (!s.busy) Object.assign(s, { reply: "", step: "", error: "", aborted: false, failed: false, busySince: Date.now() })
    s.busy = true
  }

  // finish reports the end of a task: failed, aborted (silent) or finished.
  function finish(s) {
    if (!s?.busy) return
    s.busy = false
    s.assistants.clear()
    if (s.child || s.aborted) return
    if (s.failed) {
      notify(heading(s, "failed"), s.error || "Task failed", "critical")
      return
    }
    const body = [s.reply, s.step && s.step !== s.reply ? "Last step: " + s.step : ""].filter(Boolean).join("\n")
    notify(heading(s, "finished"), body || "Task finished")
  }

  function handle(event) {
    const p = event.properties ?? event.data ?? {}
    switch (event.type) {
      case "permission.asked":
      case "permission.updated": { // name used before OpenCode v1.3
        const patterns = [].concat(p.patterns ?? p.pattern ?? []).filter(Boolean)
        notify("OpenCode needs permission", oneLine([p.permission ?? p.type ?? p.title, patterns.join(", ")].filter(Boolean).join(": ")), "critical")
        break
      }
      case "question.asked": {
        const questions = Array.isArray(p.questions) ? p.questions : []
        notify("OpenCode needs your input", oneLine(questions[0]?.question || questions[0]?.header) || "A question is waiting for your answer", "critical")
        break
      }
      case "session.created":
      case "session.updated":
        remember(p.info)
        break
      case "session.deleted":
        sessions.delete(p.sessionID ?? p.info?.id)
        break
      case "session.status": {
        if (!p.sessionID) break
        const type = p.status?.type
        if (type === "busy" || type === "retry") start(session(p.sessionID))
        else if (type === "idle") finish(sessions.get(p.sessionID))
        break
      }
      case "session.idle":
        // Sent together with session.status idle; whichever comes first wins.
        finish(sessions.get(p.sessionID))
        break
      case "session.error": {
        // Not every session error ends the task (for example a file that could
        // not be read), so only remember it; message.updated marks real failures.
        if (!p.sessionID) break
        const s = session(p.sessionID)
        if (!s) break
        if (p.error?.name === "MessageAbortedError") s.aborted = true
        else s.error = errorMessage(p.error) || s.error
        break
      }
      case "message.updated": {
        const info = p.info
        if (info?.role !== "assistant" || info.summary) break
        const s = session(info.sessionID ?? p.sessionID)
        if (!s) break
        if (info.id && !s.assistants.has(info.id)) {
          if (s.assistants.size >= MAX_ASSISTANT_MESSAGES) {
            s.assistants.delete(s.assistants.values().next().value)
          }
          s.assistants.add(info.id)
        }
        if (info.error?.name === "MessageAbortedError") s.aborted = true
        else if (info.error) {
          s.failed = true
          s.error = errorMessage(info.error) || s.error
        } else if (info.time?.completed && info.finish && !["tool-calls", "unknown"].includes(info.finish)) {
          // The model finished its turn normally, so earlier errors were recovered.
          s.failed = false
          s.error = ""
        }
        break
      }
      case "message.part.updated": {
        const part = p.part
        if (!part) break
        const s = sessions.get(part.sessionID ?? p.sessionID)
        if (!s?.busy) break
        if (part.type === "tool" && part.state?.status === "completed") {
          s.step = describeTool(part.tool, part.state)
        } else if (part.type === "text" && !part.synthetic && !part.ignored && s.assistants.has(part.messageID)) {
          if (firstLine(part.text)) s.reply = firstLine(part.text)
        }
        break
      }
      case "todo.updated": {
        const s = sessions.get(p.sessionID)
        const done = Array.isArray(p.todos) ? p.todos.filter((t) => t?.status === "completed").at(-1) : undefined
        if (s?.busy && done?.content) s.step = "Completed: " + oneLine(done.content)
        break
      }
    }
  }

  setTerminalTitle(terminal.title)

  return {
    event: async ({ event }) => {
      try {
        handle(event ?? {})
      } catch {}
    },
  }
}
