//! Go's `regexp` (RE2) through the `regex` crate. The syntax is the same; the difference is that
//! Go's `\d`, `\w`, `\s` and `\b` are ASCII-only, so they are rewritten to ASCII classes.

/// Whether `pattern` matches `text`; an invalid pattern matches nothing, as in the Go app.
pub fn is_match(pattern: &str, text: &str) -> bool {
    regex::Regex::new(&ascii_classes(pattern)).is_ok_and(|re| re.is_match(text))
}

fn ascii_classes(pattern: &str) -> String {
    let mut out = String::with_capacity(pattern.len());
    let mut chars = pattern.chars();
    let mut in_class = false;
    while let Some(c) = chars.next() {
        match c {
            '\\' => {
                let Some(next) = chars.next() else {
                    out.push('\\');
                    break;
                };
                let replacement = match (next, in_class) {
                    ('d', false) => "[0-9]",
                    ('D', false) => "[^0-9]",
                    ('w', false) => "[0-9A-Za-z_]",
                    ('W', false) => "[^0-9A-Za-z_]",
                    ('s', false) => "[\\t\\n\\f\\r ]",
                    ('S', false) => "[^\\t\\n\\f\\r ]",
                    ('b', false) => "(?-u:\\b)",
                    ('B', false) => "(?-u:\\B)",
                    ('d', true) => "0-9",
                    ('w', true) => "0-9A-Za-z_",
                    ('s', true) => "\\t\\n\\f\\r ",
                    _ => {
                        out.push('\\');
                        out.push(next);
                        continue;
                    }
                };
                out.push_str(replacement);
            }
            '[' if !in_class => {
                in_class = true;
                out.push(c);
                // A `]` right after `[` or `[^` is a literal.
                let mut rest = chars.clone();
                let mut lead = String::new();
                if rest.next() == Some('^') {
                    lead.push('^');
                    chars.next();
                }
                if chars.clone().next() == Some(']') {
                    lead.push(']');
                    chars.next();
                }
                out.push_str(&lead);
            }
            ']' if in_class => {
                in_class = false;
                out.push(c);
            }
            c => out.push(c),
        }
    }

    out
}
