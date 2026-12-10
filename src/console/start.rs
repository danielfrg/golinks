use laravel::console::{Console, command};
use laravel::prelude::*;
use laravel::process::Process;
use laravel::task;

/// Migrate the database, then serve. This is what the container runs.
#[command("start", long_running)]
pub async fn start(console: &mut Console) -> laravel::Result<u8> {
    let shutdown = console.trap_shutdown()?;
    super::migrate().await?;

    let binary = std::env::current_exe()?.to_string_lossy().into_owned();
    let mut server = Process::new([binary.as_str(), "serve"])
        .forever()
        .quietly()
        .on_output(super::forward)
        .start()?;
    // The output goes straight to the log, so nothing is left to read later.
    drop(server.chunks());

    while server.running() && !shutdown.is_requested() {
        task::select! {
            _ = shutdown.wait() => {}
            _ = task::sleep(1.second()) => {}
        }
    }

    let asked = shutdown.is_requested();
    if !asked {
        console.error("The server stopped; stopping.");
    }
    // Shorter than a container runtime's own grace period, which is 30 seconds by default...
    server.stop(25.seconds()).await?;

    Ok(u8::from(!asked))
}
