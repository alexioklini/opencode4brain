import { Schema } from "effect"
import { Ipc } from "@opencode/plugin/gui"

export const WikiIpc = Ipc.define({
  id: "opencode-wiki.snapshot",
  methods: {
    read: { output: Schema.String },
  },
})
