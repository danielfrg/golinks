use laravel::config::database::Database;
use laravel::config::{self, Env};

#[config::section]
fn database(env: &Env) -> Database {
    let mut database = Database::from_env(env);
    // Links keep whole seconds, as they always have.
    if let Some(connection) = database.connections.get_mut(&database.default) {
        connection.time_precision = 0;
    }

    database
}
