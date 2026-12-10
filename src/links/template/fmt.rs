//! The parts of Go's `fmt` and `strconv` a template's output goes through.

use super::exec::Value;

/// Go's `strconv.Quote`.
pub fn quote(s: &str) -> String {
    let mut out = String::from('"');
    for c in s.chars() {
        match c {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\u{7}' => out.push_str("\\a"),
            '\u{8}' => out.push_str("\\b"),
            '\u{c}' => out.push_str("\\f"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            '\u{b}' => out.push_str("\\v"),
            c if is_print(c) => out.push(c),
            c if (c as u32) < 0x80 => out.push_str(&format!("\\x{:02x}", c as u32)),
            c if (c as u32) < 0x10000 => out.push_str(&format!("\\u{:04x}", c as u32)),
            c => out.push_str(&format!("\\U{:08x}", c as u32)),
        }
    }
    out.push('"');
    out
}

/// Go's `unicode.IsPrint`, closely enough for a URL.
pub fn is_print(c: char) -> bool {
    c == ' '
        || !(c.is_control()
            || c.is_whitespace()
            || matches!(c, '\u{ad}' | '\u{200b}'..='\u{200f}' | '\u{2028}'..='\u{202e}' | '\u{2060}'..='\u{206f}' | '\u{feff}' | '\u{fff9}'..='\u{fffb}'))
}

/// Go's `%#U`.
pub fn unicode(c: char) -> String {
    if is_print(c) {
        format!("U+{:04X} '{c}'", c as u32)
    } else {
        format!("U+{:04X}", c as u32)
    }
}

/// Go's `strconv.FormatFloat(f, 'g', -1, 64)`.
pub fn float(f: f64) -> String {
    if f.is_nan() {
        return "NaN".into();
    }
    if f.is_infinite() {
        return if f > 0.0 { "+Inf" } else { "-Inf" }.into();
    }
    if f == 0.0 {
        return if f.is_sign_negative() { "-0" } else { "0" }.into();
    }
    let scientific = format!("{f:e}");
    let (mantissa, exponent) = scientific.split_once('e').unwrap_or((&scientific, "0"));
    let exponent: i32 = exponent.parse().unwrap_or_default();
    if !(-4..6).contains(&exponent) {
        let sign = if exponent < 0 { '-' } else { '+' };
        return format!("{mantissa}e{sign}{:02}", exponent.abs());
    }

    format!("{f}")
}

/// A value the way `fmt.Sprint` prints it with `%v`.
pub fn value(v: &Value) -> String {
    match v {
        Value::Invalid => "<nil>".into(),
        Value::Bool(b) => b.to_string(),
        Value::Int(i) | Value::Int64(i) => i.to_string(),
        Value::Byte(b) => b.to_string(),
        Value::Float(f) => float(*f),
        Value::Str(s) => s.clone(),
        Value::Strings(list) => format!("[{}]", list.join(" ")),
        Value::Values(values) => {
            let entries: Vec<String> = values.iter().map(|(k, v)| format!("{k}:[{}]", v.join(" "))).collect();
            format!("map[{}]", entries.join(" "))
        }
        Value::Time(t) => t.go_string(),
        Value::Month(t) => t.month_name().into(),
        Value::Weekday(t) => t.weekday_name().into(),
        Value::Env(env) => format!(
            "{{{} {} {}}}",
            env.path,
            env.now.go_string(),
            value(&Value::Values(env.query.clone()))
        ),
    }
}

/// Go's `fmt.Sprint`: a space between operands when neither is a string.
pub fn sprint(args: &[Value]) -> String {
    let mut out = String::new();
    for (i, arg) in args.iter().enumerate() {
        if i > 0 && !matches!(arg, Value::Str(_)) && !matches!(args[i - 1], Value::Str(_)) {
            out.push(' ');
        }
        out.push_str(&value(arg));
    }
    out
}

/// Go's `fmt.Sprintln`.
pub fn sprintln(args: &[Value]) -> String {
    let words: Vec<String> = args.iter().map(value).collect();
    words.join(" ") + "\n"
}

#[derive(Default)]
struct Spec {
    minus: bool,
    plus: bool,
    sharp: bool,
    space: bool,
    zero: bool,
    width: Option<usize>,
    precision: Option<usize>,
}

impl Spec {
    fn pad(&self, s: String) -> String {
        let Some(width) = self.width else { return s };
        let len = s.chars().count();
        if len >= width {
            return s;
        }
        let fill = width - len;
        if self.minus {
            return s + &" ".repeat(fill);
        }
        if self.zero {
            let (sign, digits) = match s.strip_prefix(['-', '+']) {
                Some(rest) => (&s[..1], rest),
                None => ("", s.as_str()),
            };
            return format!("{sign}{}{digits}", "0".repeat(fill));
        }
        " ".repeat(fill) + &s
    }

    fn sign(&self, negative: bool) -> &'static str {
        match (negative, self.plus, self.space) {
            (true, _, _) => "-",
            (false, true, _) => "+",
            (false, false, true) => " ",
            _ => "",
        }
    }
}

fn type_name(v: &Value) -> &'static str {
    v.type_name()
}

fn bad_verb(verb: char, v: &Value) -> String {
    match v {
        Value::Invalid => format!("%!{verb}(<nil>)"),
        v => format!("%!{verb}({}={})", type_name(v), value(v)),
    }
}

fn integer(v: &Value) -> Option<i128> {
    match v {
        Value::Int(i) | Value::Int64(i) => Some((*i).into()),
        Value::Byte(b) => Some((*b).into()),
        Value::Month(t) => Some(t.month().into()),
        Value::Weekday(t) => Some(t.weekday().into()),
        _ => None,
    }
}

fn format_integer(spec: &Spec, verb: char, n: i128) -> String {
    let negative = n < 0;
    let magnitude = n.unsigned_abs();
    let mut digits = match verb {
        'b' => format!("{magnitude:b}"),
        'o' | 'O' => format!("{magnitude:o}"),
        'x' => format!("{magnitude:x}"),
        'X' => format!("{magnitude:X}"),
        _ => magnitude.to_string(),
    };
    if let Some(precision) = spec.precision
        && digits.len() < precision
    {
        digits = "0".repeat(precision - digits.len()) + &digits;
    }
    let prefix = match (verb, spec.sharp) {
        ('b', true) => "0b",
        ('o', true) => "0",
        ('O', _) => "0o",
        ('x', true) => "0x",
        ('X', true) => "0X",
        _ => "",
    };
    spec.pad(format!("{}{prefix}{digits}", spec.sign(negative)))
}

fn format_one(spec: &Spec, verb: char, v: &Value) -> String {
    match verb {
        'v' => match v {
            Value::Str(s) => spec.pad(s.clone()),
            v => spec.pad(value(v)),
        },
        's' => match v {
            Value::Str(s) => {
                let s = match spec.precision {
                    Some(p) => s.chars().take(p).collect(),
                    None => s.clone(),
                };
                spec.pad(s)
            }
            Value::Time(_)
            | Value::Month(_)
            | Value::Weekday(_)
            | Value::Strings(_)
            | Value::Values(_)
            | Value::Env(_) => spec.pad(value(v)),
            v => bad_verb(verb, v),
        },
        'q' => match v {
            Value::Str(s) => spec.pad(quote(s)),
            v => match integer(v).and_then(|n| u32::try_from(n).ok()).and_then(char::from_u32) {
                Some(c) => spec.pad(format!(
                    "'{}'",
                    quote(&c.to_string()).trim_matches('"').replace("\\\"", "\"")
                )),
                None => bad_verb(verb, v),
            },
        },
        't' => match v {
            Value::Bool(b) => spec.pad(b.to_string()),
            v => bad_verb(verb, v),
        },
        'd' | 'b' | 'o' | 'O' => match integer(v) {
            Some(n) => format_integer(spec, verb, n),
            None => bad_verb(verb, v),
        },
        'x' | 'X' => match (integer(v), v) {
            (Some(n), _) => format_integer(spec, verb, n),
            (None, Value::Str(s)) => {
                let hex: String = s
                    .bytes()
                    .map(|b| {
                        if verb == 'x' {
                            format!("{b:02x}")
                        } else {
                            format!("{b:02X}")
                        }
                    })
                    .collect();
                spec.pad(hex)
            }
            (None, v) => bad_verb(verb, v),
        },
        'c' => match integer(v).and_then(|n| u32::try_from(n).ok()) {
            Some(n) => spec.pad(char::from_u32(n).unwrap_or('\u{FFFD}').to_string()),
            None => bad_verb(verb, v),
        },
        'U' => match integer(v) {
            Some(n) => spec.pad(format!("U+{n:04X}")),
            None => bad_verb(verb, v),
        },
        'e' | 'E' | 'f' | 'F' | 'g' | 'G' => match v {
            Value::Float(f) => {
                let precision = spec.precision;
                let s = match verb {
                    'f' | 'F' => format!("{:.*}", precision.unwrap_or(6), f.abs()),
                    'e' | 'E' => {
                        let s = format!("{:.*e}", precision.unwrap_or(6), f.abs());
                        let (mantissa, exponent) = s.split_once('e').unwrap_or((&s, "0"));
                        let exponent: i32 = exponent.parse().unwrap_or_default();
                        let sign = if exponent < 0 { '-' } else { '+' };
                        let s = format!("{mantissa}e{sign}{:02}", exponent.abs());
                        if verb == 'E' { s.to_uppercase() } else { s }
                    }
                    _ => float(f.abs()),
                };
                spec.pad(format!("{}{s}", spec.sign(f.is_sign_negative() && *f != 0.0)))
            }
            v => bad_verb(verb, v),
        },
        verb => bad_verb(verb, v),
    }
}

/// Go's `fmt.Sprintf`, for the verbs and flags a URL template plausibly uses.
pub fn sprintf(format: &str, args: &[Value]) -> String {
    let mut out = String::new();
    let mut chars = format.chars().peekable();
    let mut next_arg = 0;
    while let Some(c) = chars.next() {
        if c != '%' {
            out.push(c);
            continue;
        }
        let mut spec = Spec::default();
        while let Some(&flag) = chars.peek() {
            match flag {
                '-' => spec.minus = true,
                '+' => spec.plus = true,
                '#' => spec.sharp = true,
                ' ' => spec.space = true,
                '0' => spec.zero = !spec.minus,
                _ => break,
            }
            chars.next();
        }
        let number = |chars: &mut std::iter::Peekable<std::str::Chars<'_>>| {
            let mut n: Option<usize> = None;
            while let Some(d) = chars.peek().and_then(|c| c.to_digit(10)) {
                n = Some(n.unwrap_or(0) * 10 + d as usize);
                chars.next();
            }
            n
        };
        spec.width = number(&mut chars);
        if chars.peek() == Some(&'.') {
            chars.next();
            spec.precision = Some(number(&mut chars).unwrap_or(0));
        }
        let Some(verb) = chars.next() else {
            out.push_str("%!(NOVERB)");
            break;
        };
        if verb == '%' {
            out.push('%');
            continue;
        }
        let Some(arg) = args.get(next_arg) else {
            out.push_str(&format!("%!{verb}(MISSING)"));
            continue;
        };
        next_arg += 1;
        out.push_str(&format_one(&spec, verb, arg));
    }
    if next_arg < args.len() {
        let extra: Vec<String> = args[next_arg..]
            .iter()
            .map(|arg| match arg {
                Value::Invalid => "<nil>".to_owned(),
                arg => format!("{}={}", type_name(arg), value(arg)),
            })
            .collect();
        out.push_str(&format!("%!(EXTRA {})", extra.join(", ")));
    }

    out
}

/// Go's `template.HTMLEscapeString`.
pub fn html_escape(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '\0' => out.push('\u{FFFD}'),
            '"' => out.push_str("&#34;"),
            '\'' => out.push_str("&#39;"),
            '&' => out.push_str("&amp;"),
            '<' => out.push_str("&lt;"),
            '>' => out.push_str("&gt;"),
            c => out.push(c),
        }
    }
    out
}

/// Go's `template.JSEscapeString`.
pub fn js_escape(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '\\' => out.push_str("\\\\"),
            '\'' => out.push_str("\\'"),
            '"' => out.push_str("\\\""),
            '<' => out.push_str("\\u003C"),
            '>' => out.push_str("\\u003E"),
            '&' => out.push_str("\\u0026"),
            '=' => out.push_str("\\u003D"),
            c if (c as u32) < 0x20 => out.push_str(&format!("\\u00{:02X}", c as u32)),
            c if (c as u32) >= 0x80 && !is_print(c) => out.push_str(&format!("\\u{:04X}", c as u32)),
            c => out.push(c),
        }
    }
    out
}
