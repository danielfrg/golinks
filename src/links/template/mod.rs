//! Go's `text/template`, for destination templates. Short links created in the Go app hold
//! templates such as `https://www.google.com/{{if .Path}}search?q={{QueryEscape .Path}}{{end}}`,
//! so they must keep expanding exactly as they did there.

mod exec;
mod fmt;
mod lex;
mod parse;
mod regexp;

pub use exec::Env;
use exec::Output;
use parse::Templates;

const NAME: &str = "destination";

/// Go's `strconv.Quote`.
pub fn go_quote(s: &str) -> String {
    fmt::quote(s)
}

/// A parsed destination template.
pub struct Template(Templates);

impl Template {
    /// Parses a template; the error reads like Go's (`template: destination:1: unclosed action`).
    pub fn parse(text: &str) -> Result<Self, String> {
        parse::parse(NAME, text).map(Self)
    }

    /// Expands the template, failing if the output would exceed `limit` bytes.
    pub fn execute(&self, env: Env, limit: usize, limit_error: &'static str) -> Result<String, String> {
        exec::execute(&self.0, NAME, env, &Output { limit, limit_error })
    }
}
