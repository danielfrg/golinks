<script lang="ts">
  import type { Snippet } from "svelte";
  import type { HTMLAttributes } from "svelte/elements";

  interface Props extends HTMLAttributes<HTMLDivElement> {
    title: string;
    description?: string;
    icon?: Snippet;
    children?: Snippet;
  }

  let { title, description = "", icon, class: className, children, ...rest }: Props = $props();
</script>

<div class={["ds-empty-state", className]} {...rest}>
  {#if icon}<div class="ds-empty-state-icon" aria-hidden="true">{@render icon()}</div>{/if}
  <h2 class="ds-empty-state-title">{title}</h2>
  {#if description}<p class="ds-empty-state-description">{description}</p>{/if}
  {#if children}<div class="ds-empty-state-actions">{@render children()}</div>{/if}
</div>
