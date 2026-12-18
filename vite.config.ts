import { mkdirSync, writeFileSync } from 'node:fs';
import { fileURLToPath, URL } from 'node:url';
import inertia from '@inertiajs/vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { preferencesScript } from '@ui-sdk/core';
import laravel from 'laravel-vite-plugin';
import { defineConfig, lazyPlugins } from 'vite-plus';
import { colorScheme } from './resources/js/lib/color-scheme';

const preferences = `<script>${preferencesScript([colorScheme])}</script>\n`;

export default defineConfig({
    lint: {
        ignorePatterns: [
            'public/**',
            'bootstrap/ssr/**',
            'storage/**',
            'tests/fixtures/**',
            'resources/js/design-system/**',
            // node:test's `test()` returns a promise nothing awaits.
            'resources/js/**/*.test.ts',
        ],
        options: { denyWarnings: true, typeAware: true, typeCheck: true },
    },
    fmt: {
        printWidth: 120,
        tabWidth: 4,
        singleQuote: true,
        ignorePatterns: ['**/*.md', 'resources/views/**', 'resources/js/design-system/**', 'tests/fixtures/**'],
    },
    plugins: lazyPlugins(() => [
        laravel({
            input: 'resources/js/app.ts',
            refresh: ['resources/views/**'],
            // The server speaks plain HTTP.
            detectTls: false,
        }),
        inertia(),
        svelte(),
        {
            // The root view includes this before anything else, so a saved color scheme never flashes
            // the default. The server reads it from beside the built assets, so no path but /_/ and
            // /build/ is taken.
            name: 'preferences-script',
            generateBundle() {
                this.emitFile({ type: 'asset', fileName: 'preferences.html', source: preferences });
            },
            configureServer() {
                const build = fileURLToPath(new URL('./public/build/', import.meta.url));
                mkdirSync(build, { recursive: true });
                writeFileSync(`${build}preferences.html`, preferences);
            },
        },
    ]),
    resolve: { alias: { '@': fileURLToPath(new URL('./resources/js', import.meta.url)) } },
    server: {
        host: 'localhost',
        // The app writes to storage/, which is not a change to the frontend.
        watch: { ignored: ['**/storage/**'] },
    },
});
