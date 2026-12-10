//! What an agent can do: search, inspect and preview links without visiting them, and create and
//! update them with the same validation as the page and `/_/api`. Read-only mode has no writes.

use serde_json::{Value, json};

use crate::actions::links::{self, Error, Link};
use crate::links::url;

#[derive(Clone, Copy, PartialEq, Eq)]
pub enum Tool {
    CreateLink,
    GetLink,
    ResolveLink,
    SearchLinks,
    UpdateLink,
}

const ALL: [Tool; 5] = [
    Tool::CreateLink,
    Tool::GetLink,
    Tool::ResolveLink,
    Tool::SearchLinks,
    Tool::UpdateLink,
];

impl Tool {
    const fn name(self) -> &'static str {
        match self {
            Self::CreateLink => "create_link",
            Self::GetLink => "get_link",
            Self::ResolveLink => "resolve_link",
            Self::SearchLinks => "search_links",
            Self::UpdateLink => "update_link",
        }
    }

    const fn writes(self) -> bool {
        matches!(self, Self::CreateLink | Self::UpdateLink)
    }

    const fn description(self) -> &'static str {
        match self {
            Self::CreateLink => "Create a short link. Fails if its normalized name already exists.",
            Self::GetLink => "Get a short link and its stored destination without visiting it.",
            Self::ResolveLink => {
                "Preview the immediate redirect, including relative aliases, without following it or recording a visit. query is a URL query string."
            }
            Self::SearchLinks => {
                "Search short links and destinations without visiting them. Sort by name or descending clicks."
            }
            Self::UpdateLink => "Replace the destination of an existing short link.",
        }
    }

    pub fn input_schema(self) -> Value {
        let string = json!({ "type": "string" });
        match self {
            Self::CreateLink | Self::UpdateLink => json!({
                "type": "object",
                "properties": { "destination": string, "short": string },
                "required": ["short", "destination"],
                "additionalProperties": false,
            }),
            Self::GetLink => json!({
                "type": "object",
                "properties": { "short": string },
                "required": ["short"],
                "additionalProperties": false,
            }),
            Self::ResolveLink => json!({
                "type": "object",
                "properties": { "path": string, "query": string, "short": string },
                "required": ["short"],
                "additionalProperties": false,
            }),
            Self::SearchLinks => json!({
                "type": "object",
                "properties": {
                    "limit": { "type": ["null", "integer"], "description": "Maximum results, 1 to 100 (default 20)" },
                    "offset": { "type": "integer", "description": "Zero-based result offset" },
                    "query": string,
                    "sort": { "type": "string", "description": "name (default) or clicks" },
                },
                "additionalProperties": false,
            }),
        }
    }

    fn output_schema(self) -> Value {
        let link = json!({
            "type": "object",
            "properties": {
                "clicks": { "type": "integer" },
                "created": { "type": "string" },
                "lastEdit": { "type": "string" },
                "long": { "type": "string" },
                "public_url": { "type": "string" },
                "short": { "type": "string" },
            },
            "required": ["short", "long", "created", "lastEdit", "clicks", "public_url"],
            "additionalProperties": false,
        });
        match self {
            Self::CreateLink | Self::GetLink | Self::UpdateLink => link,
            Self::ResolveLink => json!({
                "type": "object",
                "properties": { "url": { "type": "string" } },
                "required": ["url"],
                "additionalProperties": false,
            }),
            Self::SearchLinks => json!({
                "type": "object",
                "properties": {
                    "links": { "type": ["null", "array"], "items": link },
                    "next_offset": { "type": ["null", "integer"] },
                    "total": { "type": "integer" },
                },
                "required": ["links", "total", "next_offset"],
                "additionalProperties": false,
            }),
        }
    }

    fn annotations(self) -> Value {
        let reads = !self.writes();
        json!({
            "destructiveHint": false,
            "idempotentHint": reads,
            "openWorldHint": false,
            "readOnlyHint": reads,
        })
    }
}

/// The tools, by name; read-only mode leaves out the ones that write.
pub fn definitions(read_only: bool) -> Value {
    ALL.into_iter()
        .filter(|tool| !(read_only && tool.writes()))
        .map(|tool| {
            json!({
                "name": tool.name(),
                "description": tool.description(),
                "annotations": tool.annotations(),
                "inputSchema": tool.input_schema(),
                "outputSchema": tool.output_schema(),
            })
        })
        .collect()
}

pub fn find(name: &str, read_only: bool) -> Option<Tool> {
    ALL.into_iter()
        .find(|tool| tool.name() == name && !(read_only && tool.writes()))
}

/// Runs a tool on arguments its schema accepted; an error is the message the agent sees.
pub async fn call(tool: Tool, arguments: &Value) -> Result<Value, String> {
    let text = |name: &str| arguments.get(name).and_then(Value::as_str).unwrap_or_default();
    match tool {
        Tool::SearchLinks => search(arguments).await,
        Tool::GetLink => links::get(text("short")).await.map(present).map_err(safe_error),
        Tool::ResolveLink => {
            let (query, problem) = url::parse_query(text("query"));
            if problem.is_some() {
                return Err("Invalid query string".into());
            }
            let destination = links::resolve(text("short"), text("path"), &query)
                .await
                .map_err(safe_error)?;
            Ok(json!({ "url": destination }))
        }
        Tool::CreateLink => links::create(text("short"), text("destination"))
            .await
            .map(present)
            .map_err(safe_error),
        Tool::UpdateLink => links::update(text("short"), text("destination"))
            .await
            .map(present)
            .map_err(safe_error),
    }
}

async fn search(arguments: &Value) -> Result<Value, String> {
    let limit = arguments.get("limit").and_then(Value::as_f64).map_or(20, |n| n as i64);
    let offset = arguments.get("offset").and_then(Value::as_f64).map_or(0, |n| n as i64);
    if !(1..=100).contains(&limit) || offset < 0 {
        return Err("limit must be 1 to 100 and offset must be nonnegative".into());
    }
    let sort = arguments.get("sort").and_then(Value::as_str).unwrap_or_default();
    if !matches!(sort, "" | "name" | "clicks") {
        return Err("sort must be name or clicks".into());
    }
    let query = arguments
        .get("query")
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_lowercase();

    let mut found: Vec<Link> = links::list()
        .await
        .map_err(safe_error)?
        .into_iter()
        .filter(|link| format!("{} {}", link.short, link.long).to_lowercase().contains(&query))
        .collect();
    found.sort_by(|a, b| {
        let by_clicks = if sort == "clicks" {
            b.clicks.cmp(&a.clicks)
        } else {
            std::cmp::Ordering::Equal
        };
        by_clicks.then_with(|| a.short.cmp(&b.short))
    });
    let total = found.len();
    let start = usize::try_from(offset).unwrap_or(usize::MAX).min(total);
    let end = start + usize::try_from(limit).unwrap_or(0).min(total - start);
    let next_offset = (end < total).then_some(end);
    let page: Vec<Value> = found[start..end].iter().cloned().map(present).collect();

    Ok(json!({ "links": page, "total": total, "next_offset": next_offset }))
}

/// A link as agents see it: with the URL it is shared as.
fn present(link: Link) -> Value {
    let mut value = serde_json::to_value(&link).unwrap_or_default();
    value["public_url"] = Value::String(links::public_url(&link.short));
    value
}

/// What an agent is told about a failure: never the database's own words.
fn safe_error(error: Error) -> String {
    match error {
        Error::NotFound => "Link not found".into(),
        Error::Conflict => "Short link already exists".into(),
        Error::ReadOnly => "Golinks is read-only".into(),
        Error::Invalid(_) => "Invalid short link or destination".into(),
        Error::Database(error) => {
            tracing::error!(%error, "MCP tool failed");
            "Links unavailable; try again".into()
        }
    }
}
