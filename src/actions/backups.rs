//! Backups: links as JSON lines and their visit history as CSV, in the Go app's formats, so a
//! backup moves between this app and the Go one in either direction.

use std::collections::{BTreeMap, HashSet};

use laravel::db;
use laravel::time::Timestamp;
use serde::Serialize;
use serde_json::Value;

use super::links;
use crate::links::{normalize, validate_destination, validate_short};

/// The most a browser may upload; the command line has no limit.
pub const MAX_IMPORT_BODY: usize = 16 << 20;

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize)]
pub struct ImportResult {
    pub imported: usize,
    pub skipped: usize,
    #[serde(rename = "skippedStats")]
    pub skipped_stats: usize,
}

#[derive(Debug, thiserror::Error)]
pub enum Error {
    /// A backup that cannot be imported; nothing of it was written.
    #[error("Invalid backup: {0}")]
    Invalid(String),
    #[error("{0}")]
    Database(laravel::Error),
}

impl From<laravel::Error> for Error {
    fn from(error: laravel::Error) -> Self {
        Self::Database(error)
    }
}

impl From<links::Error> for Error {
    fn from(error: links::Error) -> Self {
        match error {
            links::Error::Database(error) => Self::Database(error),
            other => Self::Database(laravel::Error::msg(other.to_string())),
        }
    }
}

/// Every link as one JSON object per line, written the way Go's `json.Encoder` writes it.
pub async fn export() -> Result<String, Error> {
    let mut out = String::new();
    for link in links::list().await? {
        out.push_str(&go_json(&link));
        out.push('\n');
    }
    Ok(out)
}

/// JSON with Go's escaping of `<`, `>`, `&`, U+2028 and U+2029, which only appear inside strings.
pub fn go_json(value: &impl Serialize) -> String {
    let json = serde_json::to_string(value).unwrap_or_default();
    let mut out = String::with_capacity(json.len());
    for c in json.chars() {
        match c {
            '<' => out.push_str("\\u003c"),
            '>' => out.push_str("\\u003e"),
            '&' => out.push_str("\\u0026"),
            '\u{2028}' => out.push_str("\\u2028"),
            '\u{2029}' => out.push_str("\\u2029"),
            c => out.push(c),
        }
    }
    out
}

#[derive(db::FromRow)]
struct Click {
    key: String,
    minute: Timestamp,
    clicks: i64,
}

/// Every minute's visit count as `name,unix minute,clicks`, oldest first.
pub async fn export_stats() -> Result<String, Error> {
    let clicks = db::query!(
        "SELECT l.key, c.minute, c.clicks FROM link_clicks c JOIN links l ON l.id = c.link_id
         ORDER BY c.minute, l.key"
    )
    .select_as::<Click>()
    .await?;

    Ok(clicks
        .iter()
        .map(|click| {
            format!(
                "{},{},{}\n",
                csv_field(&click.key),
                click.minute.as_second(),
                click.clicks
            )
        })
        .collect())
}

fn csv_field(field: &str) -> String {
    let needs_quotes = field.contains([',', '"', '\r', '\n']) || field.starts_with([' ', '\t']) || field == "\\.";
    if needs_quotes {
        format!("\"{}\"", field.replace('"', "\"\""))
    } else {
        field.to_owned()
    }
}

/// One link of a backup.
#[derive(Debug, Clone)]
struct Snapshot {
    short: String,
    long: String,
    created: i64,
    last_edit: i64,
    clicks: i64,
}

/// Imports a backup: links that do not exist yet, with their history. Links that already exist
/// are skipped and keep their own. Without a history file, a link's click count becomes one
/// visit bucket at its last edit. Invalid backups are rejected whole.
pub async fn import(links_jsonl: &str, stats_csv: Option<&str>) -> Result<ImportResult, Error> {
    let snapshots = parse_links(links_jsonl)?;
    let names: HashSet<String> = snapshots.iter().map(|link| normalize(&link.short)).collect();
    let mut result = ImportResult::default();
    let mut history: BTreeMap<String, Vec<(i64, i64)>> = BTreeMap::new();
    if let Some(stats) = stats_csv {
        for (row, fields) in parse_csv(stats)?.into_iter().enumerate() {
            let row = row + 1;
            let (Ok(minute), Ok(clicks)) = (fields[1].parse::<i64>(), fields[2].parse::<i64>()) else {
                return Err(invalid(format!("stats line {row}: invalid timestamp or click count")));
            };
            if clicks < 0 {
                return Err(invalid(format!("stats line {row}: invalid timestamp or click count")));
            }
            if !names.contains(&fields[0]) {
                result.skipped_stats += 1;
                continue;
            }
            history.entry(fields[0].clone()).or_default().push((minute, clicks));
        }
    }

    db::transaction(async |_| {
        for link in &snapshots {
            let key = normalize(&link.short);
            let created = timestamp(link.created)?;
            let updated = timestamp(link.last_edit)?;
            let (short, long) = (&link.short, &link.long);
            let inserted = db::query!(
                "INSERT INTO links (key, short, long, created_at, updated_at) VALUES ({key}, {short}, {long}, {created}, {updated})
                 ON CONFLICT (key) DO NOTHING"
            )
            .insert()
            .await?;
            if inserted.rows_affected() == 0 {
                result.skipped += 1;
                continue;
            }
            result.imported += 1;
            let buckets = match stats_csv {
                Some(_) => history.get(&key).cloned().unwrap_or_default(),
                None if link.clicks > 0 => vec![(link.last_edit.div_euclid(60) * 60, link.clicks)],
                None => Vec::new(),
            };
            for (minute, clicks) in buckets {
                let minute = timestamp(minute)?;
                db::query!(
                    "INSERT INTO link_clicks (link_id, minute, clicks) SELECT id, {minute}, {clicks} FROM links WHERE key = {key}
                     ON CONFLICT (link_id, minute) DO UPDATE SET clicks = clicks + excluded.clicks"
                )
                .insert()
                .await?;
            }
        }
        Ok(())
    })
    .await?;

    Ok(result)
}

fn invalid(message: String) -> Error {
    Error::Invalid(message)
}

fn timestamp(seconds: i64) -> laravel::Result<Timestamp> {
    Ok(Timestamp::from_second(seconds)?)
}

/// The links of a JSON-lines backup, validated the way they are when created.
fn parse_links(jsonl: &str) -> Result<Vec<Snapshot>, Error> {
    let mut snapshots = Vec::new();
    let mut names = HashSet::new();
    let stream = serde_json::Deserializer::from_str(jsonl).into_iter::<Value>();
    for (index, value) in stream.enumerate() {
        let record = index + 1;
        let value = value.map_err(|e| invalid(format!("links record {record}: {}", go_json_error(&e))))?;
        let link = snapshot(&value).map_err(|e| invalid(format!("links record {record}: {e}")))?;
        validate_short(&link.short).map_err(|e| invalid(format!("links record {record}: {e}")))?;
        validate_destination(&link.long).map_err(|e| invalid(format!("links record {record}: {e}")))?;
        if link.clicks < 0 {
            return Err(invalid(format!("links record {record}: clicks cannot be negative")));
        }
        if !names.insert(normalize(&link.short)) {
            return Err(invalid(format!(
                "links record {record}: duplicate normalized name {}",
                go_json(&link.short)
            )));
        }
        snapshots.push(link);
    }
    Ok(snapshots)
}

fn go_json_error(error: &serde_json::Error) -> String {
    if error.is_eof() {
        return "unexpected EOF".into();
    }
    format!("invalid JSON at line {} column {}", error.line(), error.column())
}

/// Go's `json.Decoder` into a link: field names match case-insensitively, unknown fields are
/// ignored, and missing ones are zero (a zero time is year 1).
fn snapshot(value: &Value) -> Result<Snapshot, String> {
    const ZERO_TIME: i64 = -62_135_596_800;
    let mut link = Snapshot {
        short: String::new(),
        long: String::new(),
        created: ZERO_TIME,
        last_edit: ZERO_TIME,
        clicks: 0,
    };
    let object = match value {
        Value::Object(object) => object,
        Value::Null => return Ok(link),
        other => {
            return Err(format!(
                "json: cannot unmarshal {} into Go value of type links.Link",
                kind(other)
            ));
        }
    };
    for (key, value) in object {
        let field = key.to_lowercase();
        let mismatch = |go_type: &str, name: &str| {
            format!(
                "json: cannot unmarshal {} into Go struct field Link.{name} of type {go_type}",
                kind(value)
            )
        };
        match (field.as_str(), value) {
            (_, Value::Null) => {}
            ("short", Value::String(s)) => s.clone_into(&mut link.short),
            ("long", Value::String(s)) => s.clone_into(&mut link.long),
            ("short", _) => return Err(mismatch("string", "short")),
            ("long", _) => return Err(mismatch("string", "long")),
            ("created" | "lastedit", Value::String(s)) => {
                let time: Timestamp = s.parse().map_err(|_| {
                    format!(
                        "parsing time {} as \"2006-01-02T15:04:05Z07:00\": cannot parse",
                        go_json(s)
                    )
                })?;
                if field == "created" {
                    link.created = time.as_second();
                } else {
                    link.last_edit = time.as_second();
                }
            }
            ("created", _) => return Err(mismatch("time.Time", "created")),
            ("lastedit", _) => return Err(mismatch("time.Time", "lastEdit")),
            ("clicks", Value::Number(n)) => {
                link.clicks = n.as_i64().ok_or_else(|| mismatch("int64", "clicks"))?;
            }
            ("clicks", _) => return Err(mismatch("int64", "clicks")),
            _ => {}
        }
    }
    Ok(link)
}

fn kind(value: &Value) -> &'static str {
    match value {
        Value::Null => "null",
        Value::Bool(_) => "bool",
        Value::Number(_) => "number",
        Value::String(_) => "string",
        Value::Array(_) => "array",
        Value::Object(_) => "object",
    }
}

/// Go's `csv.Reader` with three fields per record.
fn parse_csv(text: &str) -> Result<Vec<Vec<String>>, Error> {
    let mut records = Vec::new();
    let mut chars = text.chars().peekable();
    let mut line = 1;
    while chars.peek().is_some() {
        let start = line;
        let mut fields = Vec::new();
        let mut field = String::new();
        let mut quoted = false;
        let mut at_start = true;
        loop {
            let Some(c) = chars.next() else {
                if quoted {
                    return Err(invalid(format!(
                        "stats line {}: record on line {start}; parse error on line {line}, column 0: extraneous or missing \" in quoted-field",
                        records.len() + 1
                    )));
                }
                fields.push(std::mem::take(&mut field));
                break;
            };
            match c {
                '"' if at_start => quoted = true,
                '"' if quoted => {
                    if chars.peek() == Some(&'"') {
                        chars.next();
                        field.push('"');
                    } else {
                        quoted = false;
                    }
                }
                ',' if !quoted => {
                    fields.push(std::mem::take(&mut field));
                    at_start = true;
                    continue;
                }
                '\r' if !quoted && chars.peek() == Some(&'\n') => {}
                '\n' if !quoted => {
                    line += 1;
                    fields.push(std::mem::take(&mut field));
                    break;
                }
                c => {
                    if c == '\n' {
                        line += 1;
                    }
                    field.push(c);
                }
            }
            at_start = false;
        }
        if fields.len() == 1 && fields[0].is_empty() {
            continue;
        }
        if fields.len() != 3 {
            return Err(invalid(format!(
                "stats line {}: record on line {start}: wrong number of fields",
                records.len() + 1
            )));
        }
        records.push(fields);
    }
    Ok(records)
}
