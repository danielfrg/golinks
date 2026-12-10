use laravel::db::{Transaction, col};

/// Visits of a link, counted per minute. Deleting a link deletes its history.
pub async fn migrate(tx: &mut Transaction<'_>) -> laravel::Result<()> {
    tx.schema()
        .create("link_clicks", |table| {
            table.foreign_id("link_id").constrained().cascade_on_delete();
            table.timestamp("minute");
            table.integer("clicks");

            table.primary(["link_id", "minute"]);
            table.check("link_clicks_clicks_check", col("clicks").ge(0));
        })
        .await
}
