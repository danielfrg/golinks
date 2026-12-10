use laravel::prelude::*;
use serde_json::json;

use super::{Field, body, failure, ok, text};
use crate::actions::links;

pub async fn index() -> Response {
    match links::list().await {
        Ok(list) => ok(StatusCode::OK, &json!({ "links": list })),
        Err(error) => failure(error),
    }
}

pub async fn show(Params(short): Params<String>) -> Response {
    match links::get(&short).await {
        Ok(link) => ok(StatusCode::OK, &link),
        Err(error) => failure(error),
    }
}

pub async fn store(request: Request) -> Response {
    let fields = [
        Field {
            name: "short",
            required: true,
        },
        Field {
            name: "long",
            required: true,
        },
    ];
    let input = match body(&request, &fields) {
        Ok(input) => input,
        Err(response) => return response,
    };
    match links::create(text(&input, "short"), text(&input, "long")).await {
        Ok(link) => ok(StatusCode::CREATED, &link),
        Err(error) => failure(error),
    }
}

pub async fn update(Params(short): Params<String>, request: Request) -> Response {
    let input = match body(
        &request,
        &[Field {
            name: "long",
            required: true,
        }],
    ) {
        Ok(input) => input,
        Err(response) => return response,
    };
    match links::update(&short, text(&input, "long")).await {
        Ok(link) => ok(StatusCode::OK, &link),
        Err(error) => failure(error),
    }
}

pub async fn destroy(Params(short): Params<String>) -> Response {
    match links::delete(&short).await {
        Ok(()) => StatusCode::NO_CONTENT.into_response(),
        Err(error) => failure(error),
    }
}
