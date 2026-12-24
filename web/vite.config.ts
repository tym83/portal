import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// One build is one face: the mode names the directory of its entry
// (index.html) and of its result, so nothing of the other face is in it.
export default defineConfig(({ mode, command }) => {
  if (command === "build" && mode !== "client" && mode !== "partner") {
    throw new Error("build a face: vite build --mode client or --mode partner");
  }
  return {
    base: "/",
    plugins: [react()],
    build: {
      outDir: `dist/${mode}`,
      emptyOutDir: true,
      // The policy of the pages allows no data: addresses.
      assetsInlineLimit: 0,
    },
  };
});
