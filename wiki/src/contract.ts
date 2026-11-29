import { Schema } from "effect"
import { Ipc } from "@opencode/plugin/gui"

export const WikiIpc = Ipc.define({
  id: "opencode-wiki.snapshot",
  methods: {
    read: { output: Schema.String },
    // Creates a corpus for a folder: JSON {folder, name} in, JSON of the result out.
    create: { input: Schema.String, output: Schema.String },
  },
})
