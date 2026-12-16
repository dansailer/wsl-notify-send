// OpenCode V2 server plugin: shows a Windows toast through notify-send (wsl-notify-send)
// when OpenCode waits for your input (permission or form/question) and when a session finishes.
//
// Install with: notify-send --install-opencode-plugin   (writes ~/.config/opencode/plugins/wsl-notify-send.js)
// Requires `notify-send` (the wsl-notify-send wrapper) on the PATH of the OpenCode process.
import { spawn } from "node:child_process"
import { Plugin } from "@opencode/plugin"

const APP_NAME = "opencode"

function notify(summary, body, urgency = "normal") {
  const child = spawn("notify-send", ["--app-name", APP_NAME, "--urgency", urgency, "--", summary, body ?? ""], {
    stdio: "ignore",
    detached: true,
  })
  // A missing notify-send must never break OpenCode.
  child.on("error", () => {})
  child.unref()
}

export default Plugin.define({
  id: "wsl-notify-send",
  setup(ctx) {
    const controller = new AbortController()
    const busy = new Set()

    void (async () => {
      const events = ctx.event.subscribe({
        types: ["permission.asked", "form.created", "session.status", "session.idle"],
        signal: controller.signal,
      })
      for await (const event of events) {
        const data = event.data ?? {}
        switch (event.type) {
          case "permission.asked":
            notify("OpenCode needs permission", [data.action, (data.resources ?? []).join(", ")].filter(Boolean).join(": "), "critical")
            break
          case "form.created":
            notify("OpenCode needs your input", data.form?.title || "A question is waiting for your answer", "critical")
            break
          case "session.status":
            if (data.status?.type === "busy" || data.status?.type === "retry") busy.add(data.sessionID)
            else if (data.status?.type === "idle" && busy.delete(data.sessionID)) notify("OpenCode", "Session finished")
            break
          case "session.idle":
            if (busy.delete(data.sessionID)) notify("OpenCode", "Session finished")
            break
        }
      }
    })().catch(() => {})

    return () => controller.abort()
  },
})
