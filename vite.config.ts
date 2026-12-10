import { writeFileSync } from 'node:fs';
import { fileURLToPath, URL } from 'node:url';
import inertia from '@inertiajs/vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { preferencesScript } from '@ui-sdk/core';
import laravel from 'laravel-vite-plugin';
import { defineConfig, lazyPlugins } from 'vite-plus';
import { colorScheme } from './resources/js/lib/color-scheme';

export default defineConfig({
    lint: {
        ignorePatterns: [
            'public/**',
            'bootstrap/ssr/**',
            'storage/**',
            'target/**',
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
            // The Rust server uses HTTP by default.
            detectTls: false,
        }),
        inertia(),
        svelte(),
        {
            // The root view includes this before anything else, so a saved color scheme never flashes
            // the default. It is a view, not a public file, so no path but /_/ and /build/ is taken.
            name: 'preferences-script',
            buildStart() {
                writeFileSync(
                    fileURLToPath(new URL('./resources/views/preferences.html', import.meta.url)),
                    `<script>${preferencesScript([colorScheme])}</script>\n`,
                );
            },
        },
    ]),
    resolve: { alias: { '@': fileURLToPath(new URL('./resources/js', import.meta.url)) } },
    server: {
        host: 'localhost',
        // The app writes to storage/ and Cargo to target/: neither is a change to the frontend.
        watch: { ignored: ['**/storage/**', '**/target/**'] },
    },
});
