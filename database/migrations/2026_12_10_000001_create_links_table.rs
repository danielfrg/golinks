use laravel::db::Transaction;

/// A short link. `key` is the name as stored: lowercase, without hyphens, so `Meeting-Notes`
/// and `meetingnotes` are the same link.
pub async fn migrate(tx: &mut Transaction<'_>) -> laravel::Result<()> {
    tx.schema()
        .create("links", |table| {
            table.id();
            table.text("key").unique();
            table.text("short");
            table.text("long");
            table.timestamp("created_at");
            table.timestamp("updated_at");
        })
        .await
}
