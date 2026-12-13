import js from "@eslint/js";
import globals from "globals";

// The site ships plain, framework-free JavaScript served straight from
// /static. Linting exists to catch real mistakes (typos, shadowed
// globals, dead code) — not to impose a style. Warnings only, so CI
// never fails on style opinions.
export default [
  js.configs.recommended,
  {
    ignores: ["e2e/**", "node_modules/**"],
  },
  {
    files: ["ui/static/js/**/*.js"],
    languageOptions: {
      ecmaVersion: 2022,
      sourceType: "script",
      globals: {
        ...globals.browser,
      },
    },
    rules: {
      "no-unused-vars": ["warn", { args: "none", caughtErrors: "none" }],
      "no-empty": ["warn", { allowEmptyCatch: true }],
    },
  },
];