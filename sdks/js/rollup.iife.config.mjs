import { nodeResolve } from "@rollup/plugin-node-resolve";

// Bundles the compiled ESM output (build:esm runs first). rollup's typescript
// plugin calls the TypeScript compiler API, which TypeScript 7 no longer exports.
export default {
  input: "dist/esm/iife.js",
  output: {
    file: "dist/iife/funnelbarn.js",
    format: "iife",
    name: "funnelbarn",
    // Make the bundle self-contained (no external deps)
    inlineDynamicImports: true,
  },
  plugins: [nodeResolve({ browser: true })],
};
