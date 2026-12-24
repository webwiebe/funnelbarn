import { dirname, resolve } from "node:path";
import { nodeResolve } from "@rollup/plugin-node-resolve";
import terser from "@rollup/plugin-terser";

// Bundles the compiled ESM output (build:esm runs first). rollup's typescript
// plugin calls the TypeScript compiler API, which TypeScript 7 no longer exports.

// In the script-tag build the recorder is a second file, so the loader that
// imports rrweb is swapped for the one that adds a script tag.
const scriptTagRecorder = {
  name: "script-tag-recorder",
  resolveId(source, importer) {
    if (source !== "./recorder-loader.js" || !importer) return null;
    return resolve(dirname(importer), "recorder-loader.iife.js");
  },
};

export default [
  {
    input: "dist/esm/iife.js",
    output: { file: "dist/iife/funnelbarn.js", format: "iife", name: "funnelbarn" },
    plugins: [scriptTagRecorder, nodeResolve({ browser: true }), terser()],
  },
  {
    input: "dist/esm/recorder.iife.js",
    output: { file: "dist/iife/funnelbarn-recorder.js", format: "iife" },
    plugins: [nodeResolve({ browser: true }), terser()],
  },
];
