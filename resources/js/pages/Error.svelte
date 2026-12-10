<script lang="ts">

    let { error }: { error: { status: number; message: string } } = $props();
</script>

<svelte:head>
    <title>Golinks</title>
</svelte:head>

<header class="app-header">
    <a class="app-title" href="/"><h1>Golinks</h1></a>
</header>
<main class="app-shell">
    <div class="notice" role="alert">
        <p>{error.status}: {error.message}</p>
        <a class="text-link" href="/">Back to links</a>
    </div>
</main>
