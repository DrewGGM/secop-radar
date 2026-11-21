import js from "@eslint/js";
import { defineConfig } from "eslint/config";
import react from "eslint-plugin-react";
import reactHooks from "eslint-plugin-react-hooks";
import globals from "globals";
import tseslint from "typescript-eslint";

export default defineConfig(
  { ignores: ["dist", "node_modules"] },
  js.configs.recommended,
  tseslint.configs.strictTypeChecked,
  {
    languageOptions: {
      globals: globals.browser,
      parserOptions: {
        projectService: true,
        tsconfigRootDir: import.meta.dirname,
      },
    },
    rules: {
      "@typescript-eslint/no-explicit-any": "error",
      complexity: ["error", 10],
      "max-lines-per-function": ["warn", 50],
    },
  },
  {
    files: ["**/*.tsx"],
    plugins: { react },
    languageOptions: react.configs.flat.recommended.languageOptions,
    settings: { react: { version: "detect" } },
    rules: {
      ...react.configs.flat.recommended.rules,
      ...react.configs.flat["jsx-runtime"].rules,
      // Text from SECOP II reaches the page only as text nodes (TH-12).
      "react/no-danger": "error",
      "react/jsx-no-script-url": "error",
    },
  },
  reactHooks.configs.flat.recommended,
  // This file is plain JavaScript run by Node, outside tsconfig.json.
  {
    files: ["eslint.config.js"],
    extends: [tseslint.configs.disableTypeChecked],
    languageOptions: { globals: globals.node },
  },
);
