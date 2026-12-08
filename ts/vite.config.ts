import {defineConfig} from 'vitest/config'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
 plugins: [vue()],
 build: {
  lib: {entry: {index: 'src/index.ts', vue: 'src/vue.ts', native: 'src/native.ts', mobile: 'src/mobile.ts', 'mobile/shell': 'src/mobile/shell.ts', entry: 'src/entry.ts', 'vue/file-station': 'src/vue/file-station.ts', 'vue/shared-folder': 'src/vue/shared-folder.ts', 'vue/background': 'src/vue/background.ts', 'vue/executor': 'src/vue/executor.ts'}, formats: ['es'], cssFileName: 'style'},
  cssCodeSplit: false,
  rollupOptions: {external: [/^vue$/, /^@synopackageland\/ui($|\/)/, /^@lucide\/vue($|\/)/]},
 },
 test: {include: ['src/**/*.test.ts', 'test/**/*.test.ts']},
})
