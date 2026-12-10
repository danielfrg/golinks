//! Go's `text/template/parse`: the tree of a template and its parse errors.

use std::collections::HashMap;

use super::lex::{Item, Kind, Lexer};

pub const FUNCTIONS: [&str; 26] = [
    "and",
    "call",
    "html",
    "index",
    "slice",
    "js",
    "len",
    "not",
    "or",
    "print",
    "printf",
    "println",
    "urlquery",
    "eq",
    "ge",
    "gt",
    "le",
    "lt",
    "ne",
    "PathEscape",
    "QueryEscape",
    "TrimPrefix",
    "TrimSuffix",
    "ToLower",
    "ToUpper",
    "Match",
];

#[derive(Debug, Clone)]
pub enum Node {
    Text(String),
    Action(Pipe),
    If(Control),
    Range(Control),
    With(Control),
    Template {
        pos: usize,
        name: String,
        pipe: Option<Pipe>,
    },
    Break,
    Continue,
}

#[derive(Debug, Clone)]
pub struct Control {
    pub pipe: Pipe,
    pub list: Vec<Node>,
    pub else_list: Option<Vec<Node>>,
}

#[derive(Debug, Clone)]
pub struct Pipe {
    pub pos: usize,
    pub is_assign: bool,
    pub decl: Vec<String>,
    pub cmds: Vec<Command>,
}

#[derive(Debug, Clone)]
pub struct Command {
    pub pos: usize,
    pub args: Vec<Arg>,
}

#[derive(Debug, Clone)]
pub enum Number {
    Int(i64),
    Float(f64),
    /// An integer too large for `int`: an error when used.
    Overflow,
}

#[derive(Debug, Clone)]
pub enum Arg {
    Identifier {
        pos: usize,
        name: String,
    },
    Field {
        pos: usize,
        idents: Vec<String>,
    },
    Variable {
        pos: usize,
        idents: Vec<String>,
    },
    Dot {
        pos: usize,
    },
    Nil {
        pos: usize,
    },
    Bool {
        pos: usize,
        value: bool,
    },
    Number {
        pos: usize,
        text: String,
        value: Number,
    },
    String {
        pos: usize,
        quoted: String,
        text: String,
    },
    Pipe(Box<Pipe>),
    Chain {
        pos: usize,
        node: Box<Arg>,
        fields: Vec<String>,
    },
}

impl Arg {
    pub fn pos(&self) -> usize {
        match self {
            Self::Identifier { pos, .. }
            | Self::Field { pos, .. }
            | Self::Variable { pos, .. }
            | Self::Dot { pos }
            | Self::Nil { pos }
            | Self::Bool { pos, .. }
            | Self::Number { pos, .. }
            | Self::String { pos, .. }
            | Self::Chain { pos, .. } => *pos,
            Self::Pipe(pipe) => pipe.pos,
        }
    }
}

impl std::fmt::Display for Arg {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Identifier { name, .. } => f.write_str(name),
            Self::Field { idents, .. } => idents.iter().try_for_each(|ident| write!(f, ".{ident}")),
            Self::Variable { idents, .. } => f.write_str(&idents.join(".")),
            Self::Dot { .. } => f.write_str("."),
            Self::Nil { .. } => f.write_str("nil"),
            Self::Bool { value, .. } => write!(f, "{value}"),
            Self::Number { text, .. } => f.write_str(text),
            Self::String { quoted, .. } => f.write_str(quoted),
            Self::Pipe(pipe) => write!(f, "{pipe}"),
            Self::Chain { node, fields, .. } => {
                match node.as_ref() {
                    Self::Pipe(pipe) => write!(f, "({pipe})")?,
                    node => write!(f, "{node}")?,
                }
                fields.iter().try_for_each(|field| write!(f, ".{field}"))
            }
        }
    }
}

impl std::fmt::Display for Command {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        for (i, arg) in self.args.iter().enumerate() {
            if i > 0 {
                f.write_str(" ")?;
            }
            match arg {
                Arg::Pipe(pipe) => write!(f, "({pipe})")?,
                arg => write!(f, "{arg}")?,
            }
        }
        Ok(())
    }
}

impl std::fmt::Display for Pipe {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        if !self.decl.is_empty() {
            f.write_str(&self.decl.join(", "))?;
            f.write_str(if self.is_assign { " = " } else { " := " })?;
        }
        for (i, cmd) in self.cmds.iter().enumerate() {
            if i > 0 {
                f.write_str(" | ")?;
            }
            write!(f, "{cmd}")?;
        }
        Ok(())
    }
}

/// A parsed template and the templates it defines with `define` or `block`.
pub type Templates = HashMap<String, Vec<Node>>;

/// Parses `text` as the template `name`; errors read like Go's.
pub fn parse(name: &str, text: &str) -> Result<Templates, String> {
    let mut parser = Parser {
        name,
        lex: Lexer::new(text),
        token: Vec::new(),
        last_line: 1,
        vars: vec!["$".into()],
        range_depth: 0,
        stack_depth: 0,
        templates: Templates::new(),
    };
    let root = parser.parse_root()?;
    parser.add(name.to_owned(), root)?;

    Ok(parser.templates)
}

enum Ended {
    End,
    Else { pos: usize, next: Option<Kind> },
}

struct Parser<'a> {
    name: &'a str,
    lex: Lexer<'a>,
    /// Pushed-back tokens, the next one last.
    token: Vec<Item>,
    last_line: usize,
    vars: Vec<String>,
    range_depth: usize,
    stack_depth: usize,
    templates: Templates,
}

type Parsed<T> = Result<T, String>;

impl Parser<'_> {
    fn errorf(&self, message: impl std::fmt::Display) -> String {
        format!("template: {}:{}: {message}", self.name, self.last_line)
    }

    fn next(&mut self) -> Item {
        if let Some(item) = self.token.pop() {
            return item;
        }
        let item = self.lex.next_item();
        self.last_line = item.line;
        item
    }

    fn backup(&mut self, item: Item) {
        self.token.push(item);
    }

    fn peek(&mut self) -> Item {
        let item = self.next();
        self.backup(item.clone());
        item
    }

    fn next_non_space(&mut self) -> Item {
        loop {
            let item = self.next();
            if item.kind != Kind::Space {
                return item;
            }
        }
    }

    fn peek_non_space(&mut self) -> Item {
        let item = self.next_non_space();
        self.backup(item.clone());
        item
    }

    fn unexpected(&self, token: &Item, context: &str) -> String {
        if token.kind == Kind::Error {
            return self.errorf(token);
        }
        self.errorf(format!("unexpected {token} in {context}"))
    }

    fn expect(&mut self, kind: Kind, context: &str) -> Parsed<Item> {
        let token = self.next_non_space();
        if token.kind != kind {
            return Err(self.unexpected(&token, context));
        }
        Ok(token)
    }

    fn add(&mut self, name: String, root: Vec<Node>) -> Parsed<()> {
        match self.templates.get(&name) {
            Some(existing) if !is_empty(existing) => {
                if !is_empty(&root) {
                    return Err(self.errorf(format!(
                        "template: multiple definition of template {}",
                        super::fmt::quote(&name)
                    )));
                }
            }
            _ => {
                self.templates.insert(name, root);
            }
        }
        Ok(())
    }

    fn parse_root(&mut self) -> Parsed<Vec<Node>> {
        let mut root = Vec::new();
        while self.peek().kind != Kind::Eof {
            if self.peek().kind == Kind::LeftDelim {
                let delim = self.next();
                let token = self.next_non_space();
                if token.kind == Kind::Define {
                    self.parse_definition()?;
                    continue;
                }
                self.backup(token);
                self.backup(delim);
            }
            match self.text_or_action()? {
                Parsed2::Node(node) => root.push(node),
                Parsed2::Skip => {}
                Parsed2::End => return Err(self.errorf("unexpected {{end}}")),
                Parsed2::Else { .. } => return Err(self.errorf("unexpected {{else}}")),
            }
        }

        Ok(root)
    }

    fn parse_definition(&mut self) -> Parsed<()> {
        let context = "define clause";
        let token = self.next_non_space();
        if !matches!(token.kind, Kind::String | Kind::RawString) {
            return Err(self.unexpected(&token, context));
        }
        let name = unquote(&token.val).map_err(|e| self.errorf(e))?;
        self.expect(Kind::RightDelim, context)?;
        let saved = std::mem::replace(&mut self.vars, vec!["$".into()]);
        let depth = std::mem::take(&mut self.range_depth);
        let (list, end) = self.item_list()?;
        self.vars = saved;
        self.range_depth = depth;
        if !matches!(end, Ended::End) {
            return Err(self.errorf(format!("unexpected {{{{else}}}} in {context}")));
        }
        self.add(name, list)
    }

    fn item_list(&mut self) -> Parsed<(Vec<Node>, Ended)> {
        let mut list = Vec::new();
        while self.peek_non_space().kind != Kind::Eof {
            match self.text_or_action()? {
                Parsed2::Node(node) => list.push(node),
                Parsed2::Skip => {}
                Parsed2::End => return Ok((list, Ended::End)),
                Parsed2::Else { pos, next } => return Ok((list, Ended::Else { pos, next })),
            }
        }
        Err(self.errorf("unexpected EOF"))
    }

    fn text_or_action(&mut self) -> Parsed<Parsed2> {
        let token = self.next_non_space();
        match token.kind {
            Kind::Text => Ok(Parsed2::Node(Node::Text(token.val))),
            Kind::LeftDelim => self.action(),
            Kind::Comment => Ok(Parsed2::Skip),
            _ => Err(self.unexpected(&token, "input")),
        }
    }

    fn action(&mut self) -> Parsed<Parsed2> {
        let token = self.next_non_space();
        match token.kind {
            Kind::Block => return self.block_control().map(Parsed2::Node),
            Kind::Break | Kind::Continue => {
                let name = token.val.clone();
                let next = self.next_non_space();
                if next.kind != Kind::RightDelim {
                    return Err(self.unexpected(&next, &format!("{{{{{name}}}}}")));
                }
                if self.range_depth == 0 {
                    return Err(self.errorf(format!("{{{{{name}}}}} outside {{{{range}}}}")));
                }
                return Ok(Parsed2::Node(if name == "break" {
                    Node::Break
                } else {
                    Node::Continue
                }));
            }
            Kind::Else => {
                let peek = self.peek_non_space();
                if matches!(peek.kind, Kind::If | Kind::With) {
                    return Ok(Parsed2::Else {
                        pos: peek.pos,
                        next: Some(peek.kind),
                    });
                }
                let token = self.expect(Kind::RightDelim, "else")?;
                return Ok(Parsed2::Else {
                    pos: token.pos,
                    next: None,
                });
            }
            Kind::End => {
                self.expect(Kind::RightDelim, "end")?;
                return Ok(Parsed2::End);
            }
            Kind::If => return self.control("if").map(|c| Parsed2::Node(Node::If(c))),
            Kind::Range => return self.control("range").map(|c| Parsed2::Node(Node::Range(c))),
            Kind::Template => return self.template_control().map(Parsed2::Node),
            Kind::With => return self.control("with").map(|c| Parsed2::Node(Node::With(c))),
            _ => {}
        }
        self.backup(token);
        let pipe = self.pipeline("command", Kind::RightDelim)?;
        Ok(Parsed2::Node(Node::Action(pipe)))
    }

    fn control(&mut self, context: &str) -> Parsed<Control> {
        let vars = self.vars.len();
        let pipe = self.pipeline(context, Kind::RightDelim)?;
        if context == "range" {
            self.range_depth += 1;
        }
        let (list, next) = self.item_list()?;
        if context == "range" {
            self.range_depth -= 1;
        }
        let else_list = match next {
            Ended::End => None,
            Ended::Else { pos, next } => {
                if context == "if" && next == Some(Kind::If) {
                    self.next_non_space();
                    Some(vec![Node::If(self.control("if")?)])
                } else if context == "with" && next == Some(Kind::With) {
                    self.next_non_space();
                    Some(vec![Node::With(self.control("with")?)])
                } else {
                    let _ = pos;
                    let (list, next) = self.item_list()?;
                    if !matches!(next, Ended::End) {
                        return Err(self.errorf("expected end; found {{else}}"));
                    }
                    Some(list)
                }
            }
        };
        self.vars.truncate(vars);

        Ok(Control { pipe, list, else_list })
    }

    fn block_control(&mut self) -> Parsed<Node> {
        let context = "block clause";
        let token = self.next_non_space();
        let name = self.template_name(&token, context)?;
        let pipe = self.pipeline(context, Kind::RightDelim)?;
        let saved = std::mem::replace(&mut self.vars, vec!["$".into()]);
        let depth = std::mem::take(&mut self.range_depth);
        let (list, end) = self.item_list()?;
        self.vars = saved;
        self.range_depth = depth;
        if !matches!(end, Ended::End) {
            return Err(self.errorf(format!("unexpected {{{{else}}}} in {context}")));
        }
        self.add(name.clone(), list)?;

        Ok(Node::Template {
            pos: token.pos,
            name,
            pipe: Some(pipe),
        })
    }

    fn template_control(&mut self) -> Parsed<Node> {
        let context = "template clause";
        let token = self.next_non_space();
        let name = self.template_name(&token, context)?;
        let next = self.next_non_space();
        let pipe = if next.kind == Kind::RightDelim {
            None
        } else {
            self.backup(next);
            Some(self.pipeline(context, Kind::RightDelim)?)
        };

        Ok(Node::Template {
            pos: token.pos,
            name,
            pipe,
        })
    }

    fn template_name(&self, token: &Item, context: &str) -> Parsed<String> {
        match token.kind {
            Kind::String | Kind::RawString => unquote(&token.val).map_err(|e| self.errorf(e)),
            _ => Err(self.unexpected(token, context)),
        }
    }

    fn pipeline(&mut self, context: &str, end: Kind) -> Parsed<Pipe> {
        let token = self.peek_non_space();
        let mut pipe = Pipe {
            pos: token.pos,
            is_assign: false,
            decl: Vec::new(),
            cmds: Vec::new(),
        };
        loop {
            let v = self.peek_non_space();
            if v.kind != Kind::Variable {
                break;
            }
            self.next_non_space();
            let after = self.peek();
            let next = self.peek_non_space();
            match next.kind {
                Kind::Assign | Kind::Declare => {
                    pipe.is_assign = next.kind == Kind::Assign;
                    self.next_non_space();
                    pipe.decl.push(v.val.clone());
                    self.vars.push(v.val);
                }
                Kind::Char if next.val == "," => {
                    self.next_non_space();
                    pipe.decl.push(v.val.clone());
                    self.vars.push(v.val);
                    if context == "range" && pipe.decl.len() < 2 {
                        match self.peek_non_space().kind {
                            Kind::Variable | Kind::RightDelim | Kind::RightParen => continue,
                            _ => return Err(self.errorf("range can only initialize variables")),
                        }
                    }
                    return Err(self.errorf(format!("too many declarations in {context}")));
                }
                // Not a declaration: the variable, and the space after it if any, go back.
                _ if after.kind == Kind::Space => {
                    self.backup(after);
                    self.backup(v);
                }
                _ => self.backup(v),
            }
            break;
        }
        loop {
            let token = self.next_non_space();
            match token.kind {
                kind if kind == end => {
                    if pipe.cmds.is_empty() {
                        return Err(self.errorf(format!("missing value for {context}")));
                    }
                    for (i, cmd) in pipe.cmds.iter().enumerate().skip(1) {
                        if matches!(
                            cmd.args[0],
                            Arg::Bool { .. }
                                | Arg::Dot { .. }
                                | Arg::Nil { .. }
                                | Arg::Number { .. }
                                | Arg::String { .. }
                        ) {
                            return Err(self.errorf(format!("non executable command in pipeline stage {}", i + 1)));
                        }
                    }
                    return Ok(pipe);
                }
                Kind::Bool
                | Kind::CharConstant
                | Kind::Complex
                | Kind::Dot
                | Kind::Field
                | Kind::Identifier
                | Kind::Number
                | Kind::Nil
                | Kind::RawString
                | Kind::String
                | Kind::Variable
                | Kind::LeftParen => {
                    self.backup(token);
                    let command = self.command()?;
                    pipe.cmds.push(command);
                }
                _ => return Err(self.unexpected(&token, context)),
            }
        }
    }

    fn command(&mut self) -> Parsed<Command> {
        let pos = self.peek_non_space().pos;
        let mut cmd = Command { pos, args: Vec::new() };
        loop {
            self.peek_non_space();
            if let Some(operand) = self.operand()? {
                cmd.args.push(operand);
            }
            let token = self.next();
            match token.kind {
                Kind::Space => continue,
                Kind::RightDelim | Kind::RightParen => self.backup(token),
                Kind::Pipe => {}
                _ => return Err(self.unexpected(&token, "operand")),
            }
            break;
        }
        if cmd.args.is_empty() {
            return Err(self.errorf("empty command"));
        }
        Ok(cmd)
    }

    fn operand(&mut self) -> Parsed<Option<Arg>> {
        let Some(node) = self.term()? else { return Ok(None) };
        if self.peek().kind != Kind::Field {
            return Ok(Some(node));
        }
        let pos = self.peek().pos;
        let mut fields = Vec::new();
        while self.peek().kind == Kind::Field {
            fields.push(self.next().val[1..].to_owned());
        }
        Ok(Some(match node {
            Arg::Field { idents, .. } => Arg::Field {
                pos,
                idents: idents.into_iter().chain(fields).collect(),
            },
            Arg::Variable { idents, .. } => Arg::Variable {
                pos,
                idents: idents.into_iter().chain(fields).collect(),
            },
            Arg::Bool { .. } | Arg::String { .. } | Arg::Number { .. } | Arg::Nil { .. } | Arg::Dot { .. } => {
                return Err(self.errorf(format!(
                    "unexpected . after term {}",
                    super::fmt::quote(&node.to_string())
                )));
            }
            node => Arg::Chain {
                pos,
                node: Box::new(node),
                fields,
            },
        }))
    }

    fn term(&mut self) -> Parsed<Option<Arg>> {
        let token = self.next_non_space();
        let pos = token.pos;
        Ok(Some(match token.kind {
            Kind::Identifier => {
                if !FUNCTIONS.contains(&token.val.as_str()) {
                    return Err(self.errorf(format!("function {} not defined", super::fmt::quote(&token.val))));
                }
                Arg::Identifier { pos, name: token.val }
            }
            Kind::Dot => Arg::Dot { pos },
            Kind::Nil => Arg::Nil { pos },
            Kind::Variable => {
                let idents: Vec<String> = token.val.split('.').map(str::to_owned).collect();
                if !self.vars.contains(&idents[0]) {
                    return Err(self.errorf(format!("undefined variable {}", super::fmt::quote(&idents[0]))));
                }
                Arg::Variable { pos, idents }
            }
            Kind::Field => Arg::Field {
                pos,
                idents: token.val[1..].split('.').map(str::to_owned).collect(),
            },
            Kind::Bool => Arg::Bool {
                pos,
                value: token.val == "true",
            },
            Kind::CharConstant | Kind::Complex | Kind::Number => {
                let value = number(&token.val, token.kind).map_err(|e| self.errorf(e))?;
                Arg::Number {
                    pos,
                    text: token.val,
                    value,
                }
            }
            Kind::LeftParen => {
                if self.stack_depth >= 10_000 {
                    return Err(self.errorf("max expression depth exceeded"));
                }
                self.stack_depth += 1;
                let pipe = self.pipeline("parenthesized pipeline", Kind::RightParen);
                self.stack_depth -= 1;
                Arg::Pipe(Box::new(pipe?))
            }
            Kind::String | Kind::RawString => {
                let text = unquote(&token.val).map_err(|e| self.errorf(e))?;
                Arg::String {
                    pos,
                    quoted: token.val,
                    text,
                }
            }
            _ => {
                self.backup(token);
                return Ok(None);
            }
        }))
    }
}

enum Parsed2 {
    Node(Node),
    Skip,
    End,
    Else { pos: usize, next: Option<Kind> },
}

fn is_empty(list: &[Node]) -> bool {
    list.iter()
        .all(|node| matches!(node, Node::Text(text) if text.trim().is_empty()))
}

/// Go's `strconv.Unquote` for the literals a template may hold.
pub fn unquote(quoted: &str) -> Result<String, &'static str> {
    let invalid = "invalid syntax";
    let Some(quote) = quoted.chars().next() else {
        return Err(invalid);
    };
    if quoted.len() < 2 || !quoted.ends_with(quote) {
        return Err(invalid);
    }
    let body = &quoted[1..quoted.len() - 1];
    if quote == '`' {
        if body.contains('`') {
            return Err(invalid);
        }
        return Ok(body.replace('\r', ""));
    }
    if quote != '"' && quote != '\'' {
        return Err(invalid);
    }
    let mut out: Vec<u8> = Vec::new();
    let mut chars = body.chars().peekable();
    let mut count = 0;
    while let Some(c) = chars.next() {
        count += 1;
        if c == quote && quote == '\'' {
            return Err(invalid);
        }
        if c == '"' && quote == '"' {
            return Err(invalid);
        }
        if c != '\\' {
            let mut buf = [0; 4];
            out.extend_from_slice(c.encode_utf8(&mut buf).as_bytes());
            continue;
        }
        let Some(escape) = chars.next() else {
            return Err(invalid);
        };
        let simple = match escape {
            'a' => Some(7u8),
            'b' => Some(8),
            'f' => Some(12),
            'n' => Some(b'\n'),
            'r' => Some(b'\r'),
            't' => Some(b'\t'),
            'v' => Some(11),
            '\\' => Some(b'\\'),
            '\'' if quote == '\'' => Some(b'\''),
            '"' if quote == '"' => Some(b'"'),
            _ => None,
        };
        if let Some(byte) = simple {
            out.push(byte);
            continue;
        }
        let mut take = |n: usize, radix: u32| -> Result<u32, &'static str> {
            let digits: String = (0..n).filter_map(|_| chars.next()).collect();
            if digits.len() != n {
                return Err(invalid);
            }
            u32::from_str_radix(&digits, radix).map_err(|_| invalid)
        };
        match escape {
            'x' => out.push(u8::try_from(take(2, 16)?).map_err(|_| invalid)?),
            'u' | 'U' => {
                let value = take(if escape == 'u' { 4 } else { 8 }, 16)?;
                let c = char::from_u32(value).ok_or(invalid)?;
                let mut buf = [0; 4];
                out.extend_from_slice(c.encode_utf8(&mut buf).as_bytes());
            }
            '0'..='7' => {
                let rest = take(2, 8)?;
                let value = escape.to_digit(8).unwrap_or_default() * 64 + rest;
                out.push(u8::try_from(value).map_err(|_| invalid)?);
            }
            _ => return Err(invalid),
        }
    }
    if quote == '\'' && count != 1 {
        return Err(invalid);
    }

    Ok(String::from_utf8_lossy(&out).into_owned())
}

/// Go's `parse.newNumber`, for the values a destination can use.
fn number(text: &str, kind: Kind) -> Result<Number, String> {
    let illegal = || format!("illegal number syntax: {}", super::fmt::quote(text));
    if kind == Kind::CharConstant {
        let value = unquote(text).map_err(|_| illegal())?;
        let c = value.chars().next().ok_or_else(illegal)?;
        return Ok(Number::Int(i64::from(u32::from(c))));
    }
    if kind == Kind::Complex || text.ends_with('i') {
        return Err(illegal());
    }
    let clean = text.replace('_', "");
    let (negative, digits) = match clean.strip_prefix('-') {
        Some(rest) => (true, rest),
        None => (false, clean.strip_prefix('+').unwrap_or(&clean)),
    };
    let lower = digits.to_ascii_lowercase();
    let integer = if let Some(hex) = lower.strip_prefix("0x") {
        (!hex.contains('.') && !hex.contains('p')).then(|| u64::from_str_radix(hex, 16))
    } else if let Some(octal) = lower.strip_prefix("0o") {
        Some(u64::from_str_radix(octal, 8))
    } else if let Some(binary) = lower.strip_prefix("0b") {
        Some(u64::from_str_radix(binary, 2))
    } else if !lower.contains(['.', 'e']) {
        if lower.len() > 1 && lower.starts_with('0') {
            Some(u64::from_str_radix(&lower[1..], 8))
        } else {
            Some(lower.parse::<u64>())
        }
    } else {
        None
    };
    match integer {
        Some(Ok(value)) => {
            let signed = if negative {
                0i64.checked_sub_unsigned(value).ok_or(())
            } else {
                i64::try_from(value).map_err(|_| ())
            };
            Ok(signed.map_or(Number::Overflow, Number::Int))
        }
        Some(Err(_)) => Err(illegal()),
        None => {
            let value: f64 = clean.parse().map_err(|_| illegal())?;
            // A float with an integral value is also an int in Go; the executor keeps the float
            // because the text has a `.` or an exponent.
            Ok(Number::Float(value))
        }
    }
}
