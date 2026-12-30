<script lang="ts">
    import { onMount, tick } from 'svelte';
    import { page, router } from '@inertiajs/svelte';
    import { CheckIcon, ChevronDownIcon, PlusIcon, SearchIcon } from '@lucide/svelte';
    import { Button } from '@ui-sdk/svelte/button';
    import { Input, InputGroup } from '@ui-sdk/svelte/input';
    import { Preferences } from '@ui-sdk/svelte/preferences';
    import {
        Select,
        SelectContent,
        SelectItem,
        SelectItemIndicator,
        SelectLabel,
        SelectTrigger,
        SelectValue,
    } from '@ui-sdk/svelte/select';
    import { ThemeToggle } from '@/design-system/custom/theme-toggle';
    import { colorScheme } from '@/lib/color-scheme';
    import { EmptyState } from '@/design-system/custom/empty-state';
    import LinkList from '@/components/LinkList.svelte';
    import LinkEditor from '@/components/LinkEditor.svelte';
    import TemplateHelp from '@/components/TemplateHelp.svelte';
    import LinkImport from '@/components/LinkImport.svelte';
    import {
        filterLinks,
        normalize,
        readView,
        sortLinks,
        viewUrl,
        type ImportResult,
        type Link,
        type View,
    } from '@/lib/links';

    let { links, publicUrl, readOnly }: { links: Link[]; publicUrl: string; readOnly: boolean } = $props();

    // The search, the open editor and help live in the URL, so they survive reload and history.
    const view = $derived(readView(new URL(page.url, window.location.origin)));
    let query = $state(readView(new URL(window.location.href)).query);
    let sort = $state<'name' | 'clicks'>('clicks');
    let status = $state('');
    let importing = $state(false);
    let importStatus = $state('');
    const sortItems = [
        { value: 'name', label: 'Name' },
        { value: 'clicks', label: 'Most used' },
    ];
    const visible = $derived(sortLinks(filterLinks(links, query), sort));
    const editing = $derived(
        view.edit === null ? null : (links.find((link) => normalize(link.short) === normalize(view.edit!)) ?? null),
    );
    const editorOpen = $derived(!readOnly && (view.create !== null || editing !== null));

    $effect(() => {
        query = view.query;
    });

    function setView(patch: Partial<View>, replace = false) {
        if (patch.edit !== undefined || patch.create !== undefined) importing = false;
        const visit = { url: viewUrl({ ...view, ...patch }), preserveState: true, preserveScroll: true };
        if (replace) router.replace(visit);
        else router.push(visit);
    }
    async function closeEditor(focusShort?: string) {
        setView({ edit: null, create: null });
        await tick();
        const target = focusShort ? document.getElementById(`edit-${focusShort}`) : null;
        (
            target?.querySelector<HTMLButtonElement>('button') ??
            document.querySelector<HTMLButtonElement>('.new-link')
        )?.focus();
    }
    function saved(short: string) {
        const link = links.find((item) => normalize(item.short) === normalize(short));
        status = `${link?.short ?? short} saved.`;
        void closeEditor(link?.short);
    }
    function deleted(short: string) {
        status = `${short} deleted.`;
        void closeEditor();
    }
    function openImport() {
        setView({ edit: null, create: null });
        importStatus = '';
        importing = true;
    }
    async function closeImport() {
        importing = false;
        await tick();
        document.getElementById('import-action')?.focus();
    }
    function imported(result: ImportResult) {
        importStatus = `Imported ${result.imported} ${result.imported === 1 ? 'link' : 'links'}. Skipped ${result.skipped} existing ${result.skipped === 1 ? 'link' : 'links'}.`;
        if (result.skippedStats)
            importStatus += ` Skipped ${result.skippedStats} history rows for links outside the backup.`;
        void closeImport();
    }
    onMount(() => {
        // An unknown short name opens the page at its own path; later visits stay on `/`.
        if (window.location.pathname !== '/') setView({}, true);
        const onPop = () => (importing = false);
        window.addEventListener('popstate', onPop);
        return () => window.removeEventListener('popstate', onPop);
    });
</script>

<svelte:head>
    <title>Golinks</title>
</svelte:head>

<Preferences preferences={[colorScheme]}>
    <header class="app-header">
        <a
            class="app-title"
            href="/"
            onclick={(event) => {
                event.preventDefault();
                setView({ query: '', edit: null, create: null, help: false });
            }}><h1>Golinks</h1></a
        ><ThemeToggle {colorScheme} />
    </header>
    <main class="app-shell">
        <p class="sr-only" role="status" aria-live="polite">{status}</p>
        {#if importStatus}<p class="import-status" role="status">{importStatus}</p>{/if}
        {#if importing && !readOnly}<LinkImport onImport={imported} onCancel={() => void closeImport()} />{/if}
        {#if editorOpen}{#key editing?.short ?? `new-${view.create}`}<LinkEditor
                    link={editing}
                    suggested={view.create ?? ''}
                    onSave={saved}
                    onDelete={deleted}
                    onCancel={() => void closeEditor()}
                />{/key}
        {:else if view.edit !== null && !editing}<p class="notice" role="alert">
                That link no longer exists. <button class="text-link" onclick={() => void closeEditor()}
                    >Back to links</button
                >
            </p>{/if}
        <section class="directory" aria-label="Links">
            <div class="directory-toolbar">
                <InputGroup class="search-field">
                    <SearchIcon aria-hidden="true" />
                    <Input
                        type="search"
                        aria-label="Search links"
                        value={query}
                        onValueChange={(value) => {
                            query = value;
                            setView({ query: value }, true);
                        }}
                        placeholder="Search links"
                    />
                </InputGroup>
                {#if !readOnly}<Button
                        class="new-link"
                        data-variant="solid"
                        onclick={() => {
                            status = '';
                            setView({ edit: null, create: '' });
                        }}
                        disabled={editorOpen || importing}><PlusIcon aria-hidden="true" />New link</Button
                    >{/if}
                {#if readOnly}<span>Read-only</span>{/if}
                <div class="sort-label">
                    <Select
                        items={sortItems}
                        value={sort}
                        onValueChange={(value) => (sort = value === 'clicks' ? 'clicks' : 'name')}
                    >
                        <SelectLabel>Sort</SelectLabel>
                        <SelectTrigger>
                            <SelectValue />
                            <ChevronDownIcon aria-hidden="true" />
                        </SelectTrigger>
                        <SelectContent>
                            {#each sortItems as item (item.value)}
                                <SelectItem value={item.value}>
                                    {item.label}
                                    <SelectItemIndicator><CheckIcon aria-hidden="true" /></SelectItemIndicator>
                                </SelectItem>
                            {/each}
                        </SelectContent>
                    </Select>
                </div>
            </div>
            {#if links.length === 0}<EmptyState
                    title="No links yet"
                    description={readOnly
                        ? 'No links have been added to this directory.'
                        : 'Create a short name for a URL you use often.'}
                />
            {:else if visible.length === 0}<EmptyState
                    title="No matching links"
                    description="Try another name or destination."
                    ><Button onclick={() => setView({ query: '' }, true)}>Clear search</Button></EmptyState
                >
            {:else}<LinkList
                    links={visible}
                    {publicUrl}
                    {readOnly}
                    disabled={importing}
                    onEdit={(link) => {
                        status = '';
                        setView({ edit: link.short, create: null });
                    }}
                />{/if}
        </section>
        <footer class="app-footer">
            <Button
                class="footer-action"
                data-variant="link"
                onclick={() => setView({ help: !view.help })}
                aria-expanded={view.help}>Template help</Button
            ><a href="/_/export">Export links</a><a href="/_/export-stats">Export history</a
            >{#if !readOnly}<Button
                    class="footer-action"
                    data-variant="link"
                    id="import-action"
                    onclick={openImport}
                    aria-expanded={importing}
                    disabled={importing || editorOpen}>Import links</Button
                >{/if}
        </footer>
        {#if view.help}<TemplateHelp />{/if}
    </main>
</Preferences>
