use laravel::testing::prelude::*;

#[laravel::test]
async fn the_health_check_answers(app: Application) {
    app.get("/_/healthz").await.assert_ok();
}

#[laravel::test]
async fn readiness_checks_the_database(app: Application) {
    app.get("/_/readyz")
        .await
        .assert_ok()
        .assert_header("cache-control", "no-store")
        .assert_see("ok");
}

#[laravel::test]
async fn responses_never_send_a_referrer(app: Application) {
    app.get("/_/readyz")
        .await
        .assert_header("referrer-policy", "no-referrer");
}
