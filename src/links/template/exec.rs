//! Go's `text/template` executor, over the one kind of data a destination sees: the path after
//! the short name, the time, and the query string.

use std::rc::Rc;

use super::fmt;
use super::parse::{Arg, Command, Control, Node, Number, Pipe, Templates};
use crate::links::time::Time;
use crate::links::url::{self, Values};

/// What a destination template is executed with: Go's `links.Environment`.
#[derive(Debug, Clone)]
pub struct Env {
    pub path: String,
    pub now: Time,
    pub query: Values,
}

#[derive(Debug, Clone)]
pub enum Value {
    /// Go's invalid `reflect.Value`: a missing map key, or `nil`.
    Invalid,
    Bool(bool),
    Int(i64),
    Int64(i64),
    Byte(u8),
    Float(f64),
    Str(String),
    Strings(Vec<String>),
    Values(Values),
    Time(Time),
    Month(Time),
    Weekday(Time),
    Env(Rc<Env>),
}

impl Value {
    pub const fn type_name(&self) -> &'static str {
        match self {
            Self::Invalid => "<nil>",
            Self::Bool(_) => "bool",
            Self::Int(_) => "int",
            Self::Int64(_) => "int64",
            Self::Byte(_) => "uint8",
            Self::Float(_) => "float64",
            Self::Str(_) => "string",
            Self::Strings(_) => "[]string",
            Self::Values(_) => "url.Values",
            Self::Time(_) => "time.Time",
            Self::Month(_) => "time.Month",
            Self::Weekday(_) => "time.Weekday",
            Self::Env(_) => "links.Environment",
        }
    }

    fn truth(&self) -> bool {
        match self {
            Self::Invalid => false,
            Self::Bool(b) => *b,
            Self::Int(i) | Self::Int64(i) => *i != 0,
            Self::Byte(b) => *b != 0,
            Self::Float(f) => *f != 0.0,
            Self::Str(s) => !s.is_empty(),
            Self::Strings(list) => !list.is_empty(),
            Self::Values(values) => !values.is_empty(),
            // Go's Month and Weekday are integers from 1 and 0; structs are always true.
            Self::Month(_) | Self::Time(_) | Self::Env(_) => true,
            Self::Weekday(t) => t.weekday() != 0,
        }
    }
}

/// Why execution stopped.
enum Stop {
    Error(String),
    Write(String),
    Break,
    Continue,
}

type Exec<T> = Result<T, Stop>;

#[derive(Clone, Copy, PartialEq, Eq)]
enum Param {
    Str,
    Int,
    Any,
}

pub struct Output {
    pub limit: usize,
    pub limit_error: &'static str,
}

/// Runs the template `name` of `templates` over `env`; errors read like Go's.
pub fn execute(templates: &Templates, name: &str, env: Env, output: &Output) -> Result<String, String> {
    let data = Value::Env(Rc::new(env));
    let mut state = State {
        templates,
        name: name.to_owned(),
        top: name,
        vars: vec![("$".into(), data.clone())],
        at: None,
        out: String::new(),
        output,
        depth: 0,
    };
    let Some(root) = templates.get(name) else {
        return Err(format!(
            "template: {name}: {} is an incomplete or empty template",
            fmt::quote(name)
        ));
    };
    match state.walk_list(&data, root) {
        Ok(()) | Err(Stop::Break | Stop::Continue) => Ok(state.out),
        Err(Stop::Error(e) | Stop::Write(e)) => Err(e),
    }
}

struct State<'a> {
    templates: &'a Templates,
    name: String,
    top: &'a str,
    vars: Vec<(String, Value)>,
    at: Option<(usize, String)>,
    out: String,
    output: &'a Output,
    depth: usize,
}

impl State<'_> {
    fn at(&mut self, pos: usize, node: impl ToString) {
        self.at = Some((pos, node.to_string()));
    }

    fn errorf<T>(&self, message: impl std::fmt::Display) -> Exec<T> {
        Err(Stop::Error(match &self.at {
            None => format!("template: {}: {message}", self.name),
            Some((pos, context)) => format!(
                "template: {}:1:{pos}: executing {} at <{context}>: {message}",
                self.top,
                fmt::quote(&self.name)
            ),
        }))
    }

    fn write(&mut self, s: &str) -> Exec<()> {
        if self.out.len() + s.len() > self.output.limit {
            return Err(Stop::Write(self.output.limit_error.into()));
        }
        self.out.push_str(s);
        Ok(())
    }

    fn walk_list(&mut self, dot: &Value, list: &[Node]) -> Exec<()> {
        list.iter().try_for_each(|node| self.walk(dot, node))
    }

    fn walk(&mut self, dot: &Value, node: &Node) -> Exec<()> {
        match node {
            Node::Text(text) => self.write(text),
            Node::Action(pipe) => {
                self.at(pipe.pos, format!("{{{{{pipe}}}}}"));
                let value = self.eval_pipeline(dot, pipe)?;
                if pipe.decl.is_empty() {
                    self.at(pipe.pos, format!("{{{{{pipe}}}}}"));
                    let printed = match value {
                        Value::Invalid => "<no value>".to_owned(),
                        value => fmt::value(&value),
                    };
                    self.write(&printed)?;
                }
                Ok(())
            }
            Node::Break => Err(Stop::Break),
            Node::Continue => Err(Stop::Continue),
            Node::If(control) => self.walk_if_or_with(false, dot, control),
            Node::With(control) => self.walk_if_or_with(true, dot, control),
            Node::Range(control) => self.walk_range(dot, control),
            Node::Template { pos, name, pipe } => {
                let shown = match pipe {
                    Some(pipe) => format!("{{{{template {} {pipe}}}}}", fmt::quote(name)),
                    None => format!("{{{{template {}}}}}", fmt::quote(name)),
                };
                self.at(*pos, shown);
                let Some(list) = self.templates.get(name) else {
                    return self.errorf(format!("template {} not defined", fmt::quote(name)));
                };
                if self.depth == 100_000 {
                    return self.errorf("exceeded maximum template depth (100000)");
                }
                let dot = match pipe {
                    Some(pipe) => self.eval_pipeline(dot, pipe)?,
                    None => Value::Invalid,
                };
                let vars = std::mem::replace(&mut self.vars, vec![("$".into(), dot.clone())]);
                let name = std::mem::replace(&mut self.name, name.clone());
                self.depth += 1;
                let result = self.walk_list(&dot, list);
                self.depth -= 1;
                self.vars = vars;
                self.name = name;
                result
            }
        }
    }

    fn walk_if_or_with(&mut self, with: bool, dot: &Value, control: &Control) -> Exec<()> {
        let mark = self.vars.len();
        let value = self.eval_pipeline(dot, &control.pipe)?;
        let result = if value.truth() {
            self.walk_list(if with { &value } else { dot }, &control.list)
        } else if let Some(else_list) = &control.else_list {
            self.walk_list(dot, else_list)
        } else {
            Ok(())
        };
        self.vars.truncate(mark);
        result
    }

    fn walk_range(&mut self, dot: &Value, control: &Control) -> Exec<()> {
        let mark = self.vars.len();
        let value = self.eval_pipeline(dot, &control.pipe)?;
        let items: Vec<(Value, Value)> = match &value {
            Value::Int(n) | Value::Int64(n) => {
                if control.pipe.decl.len() > 1 {
                    return self.errorf(format!(
                        "can't use {} to iterate over more than one variable",
                        fmt::value(&value)
                    ));
                }
                let n = *n;
                let wrap = |i: i64| {
                    if matches!(value, Value::Int64(_)) {
                        Value::Int64(i)
                    } else {
                        Value::Int(i)
                    }
                };
                (0..n.max(0)).map(|i| (Value::Invalid, wrap(i))).collect()
            }
            Value::Byte(n) => {
                if control.pipe.decl.len() > 1 {
                    return self.errorf(format!("can't use {n} to iterate over more than one variable"));
                }
                (0..*n).map(|i| (Value::Invalid, Value::Byte(i))).collect()
            }
            Value::Strings(list) => list
                .iter()
                .enumerate()
                .map(|(i, s)| (Value::Int(i as i64), Value::Str(s.clone())))
                .collect(),
            Value::Values(values) => values
                .iter()
                .map(|(k, v)| (Value::Str(k.clone()), Value::Strings(v.clone())))
                .collect(),
            Value::Invalid => Vec::new(),
            other => return self.errorf(format!("range can't iterate over {}", fmt::value(other))),
        };
        let decl = control.pipe.decl.len();
        let iteration_mark = self.vars.len();
        for (index, elem) in &items {
            if decl > 0 {
                if control.pipe.is_assign {
                    let first = if decl > 1 { index } else { elem };
                    self.set_var(&control.pipe.decl[0], first.clone());
                } else {
                    let top = self.vars.len() - 1;
                    self.vars[top].1 = elem.clone();
                }
            }
            if decl > 1 {
                if control.pipe.is_assign {
                    self.set_var(&control.pipe.decl[1], elem.clone());
                } else {
                    let second = self.vars.len() - 2;
                    self.vars[second].1 = index.clone();
                }
            }
            let result = self.walk_list(elem, &control.list);
            self.vars.truncate(iteration_mark);
            match result {
                Ok(()) | Err(Stop::Continue) => {}
                Err(Stop::Break) => break,
                Err(stop) => return Err(stop),
            }
        }
        let result = if items.is_empty()
            && let Some(else_list) = &control.else_list
        {
            self.walk_list(dot, else_list)
        } else {
            Ok(())
        };
        self.vars.truncate(mark);
        result
    }

    fn set_var(&mut self, name: &str, value: Value) {
        if let Some(var) = self.vars.iter_mut().rev().find(|(n, _)| n == name) {
            var.1 = value;
        }
    }

    fn var_value(&self, name: &str) -> Exec<Value> {
        match self.vars.iter().rev().find(|(n, _)| n == name) {
            Some((_, value)) => Ok(value.clone()),
            None => self.errorf(format!("undefined variable: {name}")),
        }
    }

    fn eval_pipeline(&mut self, dot: &Value, pipe: &Pipe) -> Exec<Value> {
        self.at(pipe.pos, pipe);
        let mut value: Option<Value> = None;
        for cmd in &pipe.cmds {
            value = Some(self.eval_command(dot, cmd, value)?);
        }
        let value = value.unwrap_or(Value::Invalid);
        for name in &pipe.decl {
            if pipe.is_assign {
                self.set_var(name, value.clone());
            } else {
                self.vars.push((name.clone(), value.clone()));
            }
        }
        Ok(value)
    }

    fn not_a_function(&self, args: &[Arg], final_value: Option<&Value>) -> Exec<()> {
        if args.len() > 1 || final_value.is_some() {
            return self.errorf(format!("can't give argument to non-function {}", args[0]));
        }
        Ok(())
    }

    fn eval_command(&mut self, dot: &Value, cmd: &Command, final_value: Option<Value>) -> Exec<Value> {
        let first = &cmd.args[0];
        match first {
            Arg::Field { pos, idents } => {
                self.at(*pos, first);
                return self.eval_field_chain(dot, dot.clone(), first, idents, &cmd.args, final_value);
            }
            Arg::Chain { .. } => return self.eval_chain(dot, first, &cmd.args, final_value),
            Arg::Identifier { pos, name } => {
                self.at(*pos, first);
                return self.eval_call(
                    dot,
                    Callee::Function(name),
                    &cmd.to_string(),
                    cmd.pos,
                    name,
                    &cmd.args,
                    final_value,
                );
            }
            Arg::Pipe(pipe) => {
                self.not_a_function(&cmd.args, final_value.as_ref())?;
                return self.eval_pipeline(dot, pipe);
            }
            Arg::Variable { .. } => return self.eval_variable(dot, first, &cmd.args, final_value),
            _ => {}
        }
        self.at(first.pos(), first);
        self.not_a_function(&cmd.args, final_value.as_ref())?;
        match first {
            Arg::Bool { value, .. } => Ok(Value::Bool(*value)),
            Arg::Dot { .. } => Ok(dot.clone()),
            Arg::Nil { .. } => self.errorf("nil is not a command"),
            Arg::Number { .. } => self.ideal_constant(first),
            Arg::String { text, .. } => Ok(Value::Str(text.clone())),
            _ => self.errorf(format!("can't evaluate command {}", fmt::quote(&first.to_string()))),
        }
    }

    fn ideal_constant(&mut self, node: &Arg) -> Exec<Value> {
        let Arg::Number { pos, text, value } = node else {
            unreachable!()
        };
        self.at(*pos, text);
        match value {
            Number::Float(f) => Ok(Value::Float(*f)),
            Number::Int(i) => Ok(Value::Int(*i)),
            Number::Overflow => self.errorf(format!("{text} overflows int")),
        }
    }

    fn eval_chain(&mut self, dot: &Value, chain: &Arg, args: &[Arg], final_value: Option<Value>) -> Exec<Value> {
        let Arg::Chain { pos, node, fields } = chain else {
            unreachable!()
        };
        self.at(*pos, chain);
        if matches!(node.as_ref(), Arg::Nil { .. }) {
            return self.errorf(format!("indirection through explicit nil in {chain}"));
        }
        let receiver = self.eval_arg(dot, None, node)?;
        self.eval_field_chain(dot, receiver, chain, fields, args, final_value)
    }

    fn eval_variable(&mut self, dot: &Value, variable: &Arg, args: &[Arg], final_value: Option<Value>) -> Exec<Value> {
        let Arg::Variable { pos, idents } = variable else {
            unreachable!()
        };
        self.at(*pos, variable);
        let value = self.var_value(&idents[0])?;
        if idents.len() == 1 {
            self.not_a_function(args, final_value.as_ref())?;
            return Ok(value);
        }
        self.eval_field_chain(dot, value, variable, &idents[1..], args, final_value)
    }

    fn eval_field_chain(
        &mut self,
        dot: &Value,
        receiver: Value,
        node: &Arg,
        idents: &[String],
        args: &[Arg],
        final_value: Option<Value>,
    ) -> Exec<Value> {
        let mut receiver = receiver;
        let (last, rest) = idents.split_last().unwrap_or_else(|| unreachable!());
        for ident in rest {
            receiver = self.eval_field(dot, ident, node, &[], None, receiver)?;
        }
        self.eval_field(dot, last, node, args, final_value, receiver)
    }

    fn eval_field(
        &mut self,
        dot: &Value,
        name: &str,
        node: &Arg,
        args: &[Arg],
        final_value: Option<Value>,
        receiver: Value,
    ) -> Exec<Value> {
        if matches!(receiver, Value::Invalid) {
            return Ok(Value::Invalid);
        }
        if let Some(method) = Method::of(&receiver, name) {
            return self.eval_call(
                dot,
                Callee::Method(method, receiver),
                &node.to_string(),
                node.pos(),
                name,
                args,
                final_value,
            );
        }
        let has_args = args.len() > 1 || final_value.is_some();
        match &receiver {
            Value::Env(env) => {
                let field = match name {
                    "Path" => Some(Value::Str(env.path.clone())),
                    "Now" => Some(Value::Time(env.now)),
                    "Query" => Some(Value::Values(env.query.clone())),
                    _ => None,
                };
                if let Some(field) = field {
                    if has_args {
                        return self.errorf(format!("{name} has arguments but cannot be invoked as function"));
                    }
                    return Ok(field);
                }
            }
            Value::Time(_) if matches!(name, "wall" | "ext" | "loc") => {
                return self.errorf(format!("{name} is an unexported field of struct type time.Time"));
            }
            Value::Values(values) => {
                if has_args {
                    return self.errorf(format!("{name} is not a method but has arguments"));
                }
                return Ok(values
                    .get(name)
                    .map_or(Value::Invalid, |list| Value::Strings(list.clone())));
            }
            _ => {}
        }
        self.errorf(format!("can't evaluate field {name} in type {}", receiver.type_name()))
    }

    #[allow(clippy::too_many_arguments)]
    fn eval_call(
        &mut self,
        dot: &Value,
        callee: Callee<'_>,
        node: &str,
        node_pos: usize,
        name: &str,
        args: &[Arg],
        final_value: Option<Value>,
    ) -> Exec<Value> {
        let args = if args.is_empty() { args } else { &args[1..] };
        let signature = callee.signature();
        let num_in = args.len() + usize::from(final_value.is_some());
        if signature.variadic.is_some() {
            let fixed = signature.params.len();
            if num_in < fixed {
                return self.errorf(format!(
                    "wrong number of args for {name}: want at least {fixed} got {}",
                    args.len()
                ));
            }
        } else if num_in != signature.params.len() {
            return self.errorf(format!(
                "wrong number of args for {name}: want {} got {num_in}",
                signature.params.len()
            ));
        }
        if let Some(results) = signature.bad_results {
            return self.errorf(format!(
                "can't call method/function {} with {results} results",
                fmt::quote(name)
            ));
        }

        if let Callee::Function(function @ ("and" | "or")) = callee {
            let mut value = Value::Invalid;
            for arg in args {
                value = self.eval_arg(dot, Some(Param::Any), arg)?;
                if value.truth() == (function == "or") {
                    return Ok(value);
                }
            }
            if let Some(final_value) = final_value {
                value = final_value;
            }
            return Ok(value);
        }

        let mut argv = Vec::with_capacity(num_in);
        for (i, arg) in args.iter().enumerate() {
            let param = signature
                .params
                .get(i)
                .copied()
                .or(signature.variadic)
                .unwrap_or(Param::Any);
            argv.push(self.eval_arg(dot, Some(param), arg)?);
        }
        if let Some(final_value) = final_value {
            let param = if signature.variadic.is_some() && num_in > signature.params.len() {
                signature.variadic.unwrap_or(Param::Any)
            } else {
                signature.params.last().copied().unwrap_or(Param::Any)
            };
            argv.push(self.validate_type(final_value, Some(param))?);
        }
        if let Callee::Function("call") = callee {
            let callee_name = args.first().map_or_else(|| fmt::value(&argv[0]), ToString::to_string);
            let error = match &argv[0] {
                Value::Invalid => "call of nil".to_owned(),
                value => format!("non-function {callee_name} of type {}", value.type_name()),
            };
            self.at(node_pos, node);
            return self.errorf(format!("error calling call: {error}"));
        }
        match callee.call(argv) {
            Ok(value) => Ok(value),
            Err(error) => {
                self.at(node_pos, node);
                self.errorf(format!("error calling {name}: {error}"))
            }
        }
    }

    fn validate_type(&self, value: Value, param: Option<Param>) -> Exec<Value> {
        let Some(param) = param else { return Ok(value) };
        match (param, &value) {
            (Param::Any, _) | (Param::Str, Value::Str(_)) | (Param::Int, Value::Int(_)) => Ok(value),
            (Param::Str, Value::Invalid) => self.errorf("invalid value; expected string"),
            (Param::Int, Value::Invalid) => self.errorf("invalid value; expected int"),
            (Param::Str, other) => self.errorf(format!(
                "wrong type for value; expected string; got {}",
                other.type_name()
            )),
            (Param::Int, other) => {
                self.errorf(format!("wrong type for value; expected int; got {}", other.type_name()))
            }
        }
    }

    fn eval_arg(&mut self, dot: &Value, param: Option<Param>, arg: &Arg) -> Exec<Value> {
        self.at(arg.pos(), arg);
        match arg {
            Arg::Dot { .. } => return self.validate_type(dot.clone(), param),
            Arg::Nil { .. } => {
                return match param {
                    None | Some(Param::Any) => Ok(Value::Invalid),
                    Some(Param::Str) => self.errorf("cannot assign nil to string"),
                    Some(Param::Int) => self.errorf("cannot assign nil to int"),
                };
            }
            Arg::Field { idents, .. } => {
                let value = self.eval_field_chain(dot, dot.clone(), arg, idents, std::slice::from_ref(arg), None)?;
                return self.validate_type(value, param);
            }
            Arg::Variable { .. } => {
                let value = self.eval_variable(dot, arg, &[], None)?;
                return self.validate_type(value, param);
            }
            Arg::Pipe(pipe) => {
                let value = self.eval_pipeline(dot, pipe)?;
                return self.validate_type(value, param);
            }
            Arg::Identifier { name, .. } => {
                let value = self.eval_call(dot, Callee::Function(name), name, arg.pos(), name, &[], None)?;
                return self.validate_type(value, param);
            }
            Arg::Chain { .. } => {
                let value = self.eval_chain(dot, arg, &[], None)?;
                return self.validate_type(value, param);
            }
            _ => {}
        }
        match param {
            Some(Param::Str) => match arg {
                Arg::String { text, .. } => Ok(Value::Str(text.clone())),
                _ => self.errorf(format!("expected string; found {arg}")),
            },
            Some(Param::Int) => match arg {
                Arg::Number {
                    value: Number::Int(i), ..
                } => Ok(Value::Int(*i)),
                _ => self.errorf(format!("expected integer; found {arg}")),
            },
            None | Some(Param::Any) => match arg {
                Arg::Bool { value, .. } => Ok(Value::Bool(*value)),
                Arg::Number { .. } => self.ideal_constant(arg),
                Arg::String { text, .. } => Ok(Value::Str(text.clone())),
                _ => self.errorf(format!("can't handle assignment of {arg} to empty interface argument")),
            },
        }
    }
}

#[derive(Clone, Copy)]
enum Method {
    TimeFormat,
    TimeYear,
    TimeMonth,
    TimeDay,
    TimeHour,
    TimeMinute,
    TimeSecond,
    TimeNanosecond,
    TimeYearDay,
    TimeWeekday,
    TimeUnix,
    TimeUnixMilli,
    TimeUnixMicro,
    TimeUnixNano,
    TimeAddDate,
    TimeUtc,
    TimeString,
    TimeIsZero,
    /// A method that exists on Go's `time.Time` but returns more than one value.
    TimeMultiple(usize),
    NameString,
    ValuesGet,
    ValuesHas,
    ValuesEncode,
    /// `Set`, `Add` and `Del` exist on `url.Values` but return nothing.
    ValuesNoResult,
}

impl Method {
    fn of(receiver: &Value, name: &str) -> Option<Self> {
        Some(match (receiver, name) {
            (Value::Time(_), "Format") => Self::TimeFormat,
            (Value::Time(_), "Year") => Self::TimeYear,
            (Value::Time(_), "Month") => Self::TimeMonth,
            (Value::Time(_), "Day") => Self::TimeDay,
            (Value::Time(_), "Hour") => Self::TimeHour,
            (Value::Time(_), "Minute") => Self::TimeMinute,
            (Value::Time(_), "Second") => Self::TimeSecond,
            (Value::Time(_), "Nanosecond") => Self::TimeNanosecond,
            (Value::Time(_), "YearDay") => Self::TimeYearDay,
            (Value::Time(_), "Weekday") => Self::TimeWeekday,
            (Value::Time(_), "Unix") => Self::TimeUnix,
            (Value::Time(_), "UnixMilli") => Self::TimeUnixMilli,
            (Value::Time(_), "UnixMicro") => Self::TimeUnixMicro,
            (Value::Time(_), "UnixNano") => Self::TimeUnixNano,
            (Value::Time(_), "AddDate") => Self::TimeAddDate,
            (Value::Time(_), "UTC" | "Local" | "Round" | "Truncate") if name == "UTC" || name == "Local" => {
                Self::TimeUtc
            }
            (Value::Time(_), "String") => Self::TimeString,
            (Value::Time(_), "IsZero") => Self::TimeIsZero,
            (Value::Time(_), "Clock" | "Date") => Self::TimeMultiple(3),
            (Value::Time(_), "ISOWeek") => Self::TimeMultiple(2),
            (Value::Month(_) | Value::Weekday(_), "String") => Self::NameString,
            (Value::Values(_), "Get") => Self::ValuesGet,
            (Value::Values(_), "Has") => Self::ValuesHas,
            (Value::Values(_), "Encode") => Self::ValuesEncode,
            (Value::Values(_), "Set" | "Add" | "Del") => Self::ValuesNoResult,
            _ => return None,
        })
    }
}

enum Callee<'a> {
    Function(&'a str),
    Method(Method, Value),
}

struct Signature {
    params: Vec<Param>,
    variadic: Option<Param>,
    bad_results: Option<usize>,
}

impl Signature {
    fn fixed(params: &[Param]) -> Self {
        Self {
            params: params.to_vec(),
            variadic: None,
            bad_results: None,
        }
    }

    fn variadic(params: &[Param], rest: Param) -> Self {
        Self {
            params: params.to_vec(),
            variadic: Some(rest),
            bad_results: None,
        }
    }
}

impl Callee<'_> {
    fn signature(&self) -> Signature {
        use Param::{Any, Int, Str};
        match self {
            Self::Function(name) => match *name {
                "and" | "or" | "eq" | "index" | "slice" | "call" => Signature::variadic(&[Any], Any),
                "not" | "len" => Signature::fixed(&[Any]),
                "ne" | "lt" | "le" | "gt" | "ge" => Signature::fixed(&[Any, Any]),
                "html" | "js" | "urlquery" | "print" | "println" => Signature::variadic(&[], Any),
                "printf" => Signature::variadic(&[Str], Any),
                "PathEscape" | "QueryEscape" | "ToLower" | "ToUpper" => Signature::fixed(&[Str]),
                "TrimPrefix" | "TrimSuffix" | "Match" => Signature::fixed(&[Str, Str]),
                _ => unreachable!("the parser only accepts known functions"),
            },
            Self::Method(method, _) => match method {
                Method::TimeFormat | Method::ValuesGet | Method::ValuesHas => Signature::fixed(&[Str]),
                Method::TimeAddDate => Signature::fixed(&[Int, Int, Int]),
                Method::TimeMultiple(results) => Signature {
                    bad_results: Some(*results),
                    ..Signature::fixed(&[])
                },
                Method::ValuesNoResult => Signature {
                    bad_results: Some(0),
                    ..Signature::fixed(&[Str, Str])
                },
                _ => Signature::fixed(&[]),
            },
        }
    }

    fn call(self, argv: Vec<Value>) -> Result<Value, String> {
        let text = |i: usize| match &argv[i] {
            Value::Str(s) => s.clone(),
            _ => String::new(),
        };
        let int = |i: usize| match &argv[i] {
            Value::Int(n) => *n,
            _ => 0,
        };
        match self {
            Self::Method(method, receiver) => {
                let time = match &receiver {
                    Value::Time(t) | Value::Month(t) | Value::Weekday(t) => Some(*t),
                    _ => None,
                };
                let t = time.unwrap_or(Time::from_unix(0, 0));
                let values = match &receiver {
                    Value::Values(values) => values.clone(),
                    _ => Values::new(),
                };
                Ok(match method {
                    Method::TimeFormat => Value::Str(t.format(&text(0))),
                    Method::TimeYear => Value::Int(t.year()),
                    Method::TimeMonth => Value::Month(t),
                    Method::TimeDay => Value::Int(t.day().into()),
                    Method::TimeHour => Value::Int(t.hour().into()),
                    Method::TimeMinute => Value::Int(t.minute().into()),
                    Method::TimeSecond => Value::Int(t.second().into()),
                    Method::TimeNanosecond => Value::Int(t.nanosecond().into()),
                    Method::TimeYearDay => Value::Int(t.year_day().into()),
                    Method::TimeWeekday => Value::Weekday(t),
                    Method::TimeUnix => Value::Int64(t.unix()),
                    Method::TimeUnixMilli => Value::Int64(t.unix() * 1000 + i64::from(t.nanosecond() / 1_000_000)),
                    Method::TimeUnixMicro => Value::Int64(t.unix() * 1_000_000 + i64::from(t.nanosecond() / 1000)),
                    Method::TimeUnixNano => Value::Int64(t.unix() * 1_000_000_000 + i64::from(t.nanosecond())),
                    Method::TimeAddDate => Value::Time(t.add_date(int(0), int(1), int(2))),
                    Method::TimeUtc => Value::Time(t),
                    Method::TimeString => Value::Str(t.go_string()),
                    Method::TimeIsZero => Value::Bool(false),
                    Method::NameString => Value::Str(fmt::value(&receiver)),
                    Method::ValuesGet => Value::Str(
                        values
                            .get(&text(0))
                            .and_then(|v| v.first())
                            .cloned()
                            .unwrap_or_default(),
                    ),
                    Method::ValuesHas => Value::Bool(values.contains_key(&text(0))),
                    Method::ValuesEncode => Value::Str(url::encode_query(&values)),
                    Method::TimeMultiple(_) | Method::ValuesNoResult => unreachable!("rejected before the call"),
                })
            }
            Self::Function(name) => builtin(name, argv),
        }
    }
}

fn eval_args(argv: &[Value]) -> String {
    if let [Value::Str(s)] = argv {
        return s.clone();
    }
    let printable: Vec<Value> = argv
        .iter()
        .map(|v| match v {
            Value::Invalid => Value::Str("<no value>".into()),
            v => v.clone(),
        })
        .collect();
    fmt::sprint(&printable)
}

fn builtin(name: &str, argv: Vec<Value>) -> Result<Value, String> {
    let text = |i: usize| match &argv[i] {
        Value::Str(s) => s.clone(),
        _ => String::new(),
    };
    Ok(match name {
        "not" => Value::Bool(!argv[0].truth()),
        "len" => Value::Int(match &argv[0] {
            Value::Str(s) => s.len() as i64,
            Value::Strings(list) => list.len() as i64,
            Value::Values(values) => values.len() as i64,
            Value::Invalid => return Err("reflect: call of reflect.Value.Type on zero Value".into()),
            other => return Err(format!("len of type {}", other.type_name())),
        }),
        "index" => index(&argv[0], &argv[1..])?,
        "slice" => slice(&argv[0], &argv[1..])?,
        "eq" => Value::Bool(eq(&argv[0], &argv[1..])?),
        "ne" => Value::Bool(!eq(&argv[0], &argv[1..])?),
        "lt" => Value::Bool(lt(&argv[0], &argv[1])?),
        "le" => Value::Bool(lt(&argv[0], &argv[1])? || eq(&argv[0], &argv[1..])?),
        "gt" => Value::Bool(!(lt(&argv[0], &argv[1])? || eq(&argv[0], &argv[1..])?)),
        "ge" => Value::Bool(!lt(&argv[0], &argv[1])?),
        "html" => Value::Str(fmt::html_escape(&eval_args(&argv))),
        "js" => Value::Str(fmt::js_escape(&eval_args(&argv))),
        "urlquery" => Value::Str(url::query_escape(&eval_args(&argv))),
        "print" => Value::Str(fmt::sprint(&argv)),
        "println" => Value::Str(fmt::sprintln(&argv)),
        "printf" => Value::Str(fmt::sprintf(&text(0), &argv[1..])),
        "PathEscape" => Value::Str(url::path_escape(&text(0))),
        "QueryEscape" => Value::Str(url::query_escape(&text(0))),
        "ToLower" => Value::Str(text(0).to_lowercase()),
        "ToUpper" => Value::Str(text(0).to_uppercase()),
        "TrimPrefix" => Value::Str(text(0).strip_prefix(&text(1)).map_or_else(|| text(0), str::to_owned)),
        "TrimSuffix" => Value::Str(text(0).strip_suffix(&text(1)).map_or_else(|| text(0), str::to_owned)),
        "Match" => Value::Bool(super::regexp::is_match(&text(0), &text(1))),
        _ => unreachable!("the parser only accepts known functions"),
    })
}

fn index_arg(index: &Value, cap: usize) -> Result<usize, String> {
    let x = match index {
        Value::Int(i) | Value::Int64(i) => *i,
        Value::Byte(b) => i64::from(*b),
        Value::Month(t) => t.month().into(),
        Value::Weekday(t) => t.weekday().into(),
        Value::Invalid => return Err("cannot index slice/array with nil".into()),
        other => return Err(format!("cannot index slice/array with type {}", other.type_name())),
    };
    match usize::try_from(x) {
        Ok(x) if x <= cap => Ok(x),
        _ => Err(format!("index out of range: {x}")),
    }
}

fn index(item: &Value, indexes: &[Value]) -> Result<Value, String> {
    if matches!(item, Value::Invalid) {
        return Err("index of untyped nil".into());
    }
    let mut item = item.clone();
    for index in indexes {
        item = match &item {
            Value::Str(s) => {
                let x = index_arg(index, s.len())?;
                Value::Byte(*s.as_bytes().get(x).ok_or("reflect: string index out of range")?)
            }
            Value::Strings(list) => {
                let x = index_arg(index, list.len())?;
                Value::Str(list.get(x).ok_or("reflect: slice index out of range")?.clone())
            }
            Value::Values(values) => match index {
                Value::Str(key) => Value::Strings(values.get(key).cloned().unwrap_or_default()),
                Value::Invalid => Value::Strings(values.get("").cloned().unwrap_or_default()),
                other => return Err(format!("value has type {}; should be string", other.type_name())),
            },
            other => return Err(format!("can't index item of type {}", other.type_name())),
        };
    }
    Ok(item)
}

fn slice(item: &Value, indexes: &[Value]) -> Result<Value, String> {
    if matches!(item, Value::Invalid) {
        return Err("slice of untyped nil".into());
    }
    if indexes.len() > 3 {
        return Err(format!("too many slice indexes: {}", indexes.len()));
    }
    let (len, cap) = match item {
        Value::Str(s) => {
            if indexes.len() == 3 {
                return Err("cannot 3-index slice a string".into());
            }
            (s.len(), s.len())
        }
        Value::Strings(list) => (list.len(), list.len()),
        other => return Err(format!("can't slice item of type {}", other.type_name())),
    };
    let mut idx = [0, len, 0];
    for (i, index) in indexes.iter().enumerate() {
        idx[i] = index_arg(index, cap)?;
    }
    if idx[0] > idx[1] {
        return Err(format!("invalid slice index: {} > {}", idx[0], idx[1]));
    }
    if indexes.len() == 3 && idx[1] > idx[2] {
        return Err(format!("invalid slice index: {} > {}", idx[1], idx[2]));
    }
    Ok(match item {
        Value::Str(s) => Value::Str(String::from_utf8_lossy(&s.as_bytes()[idx[0]..idx[1]]).into_owned()),
        Value::Strings(list) => Value::Strings(list[idx[0]..idx[1]].to_vec()),
        _ => unreachable!(),
    })
}

#[derive(PartialEq, Eq, Clone, Copy)]
enum Kind {
    Invalid,
    Bool,
    Int,
    Uint,
    Float,
    Str,
}

fn basic_kind(v: &Value) -> Kind {
    match v {
        Value::Bool(_) => Kind::Bool,
        Value::Int(_) | Value::Int64(_) | Value::Month(_) | Value::Weekday(_) => Kind::Int,
        Value::Byte(_) => Kind::Uint,
        Value::Float(_) => Kind::Float,
        Value::Str(_) => Kind::Str,
        _ => Kind::Invalid,
    }
}

fn as_int(v: &Value) -> i64 {
    match v {
        Value::Int(i) | Value::Int64(i) => *i,
        Value::Byte(b) => (*b).into(),
        Value::Month(t) => t.month().into(),
        Value::Weekday(t) => t.weekday().into(),
        _ => 0,
    }
}

fn eq(a: &Value, others: &[Value]) -> Result<bool, String> {
    if others.is_empty() {
        return Err("missing argument for comparison".into());
    }
    let k1 = basic_kind(a);
    for b in others {
        let k2 = basic_kind(b);
        let truth = if k1 == k2 {
            match (k1, a, b) {
                (Kind::Bool, Value::Bool(x), Value::Bool(y)) => x == y,
                (Kind::Float, Value::Float(x), Value::Float(y)) => x == y,
                (Kind::Str, Value::Str(x), Value::Str(y)) => x == y,
                (Kind::Int | Kind::Uint, _, _) => as_int(a) == as_int(b),
                _ => match (a, b) {
                    (Value::Invalid, Value::Invalid) => true,
                    (Value::Invalid, Value::Strings(list)) | (Value::Strings(list), Value::Invalid) => list.is_empty(),
                    (Value::Invalid, Value::Values(v)) | (Value::Values(v), Value::Invalid) => v.is_empty(),
                    (Value::Invalid, _) | (_, Value::Invalid) => false,
                    (Value::Time(x), Value::Time(y)) => x == y,
                    (x, y) if std::mem::discriminant(x) != std::mem::discriminant(y) => {
                        return Err(format!(
                            "non-comparable types {}: {}, {}: {}",
                            fmt::value(x),
                            x.type_name(),
                            y.type_name(),
                            fmt::value(y)
                        ));
                    }
                    (x, _) => return Err(format!("non-comparable type {}: {}", fmt::value(b), x.type_name())),
                },
            }
        } else {
            match (k1, k2) {
                (Kind::Int, Kind::Uint) | (Kind::Uint, Kind::Int) => as_int(a) >= 0 && as_int(a) == as_int(b),
                _ if !matches!(a, Value::Invalid) && !matches!(b, Value::Invalid) => {
                    return Err(format!(
                        "incompatible types for comparison: {} and {}",
                        a.type_name(),
                        b.type_name()
                    ));
                }
                _ => false,
            }
        };
        if truth {
            return Ok(true);
        }
    }
    Ok(false)
}

fn lt(a: &Value, b: &Value) -> Result<bool, String> {
    let (k1, k2) = (basic_kind(a), basic_kind(b));
    if k1 == Kind::Invalid || k2 == Kind::Invalid {
        return Err("invalid type for comparison".into());
    }
    if k1 != k2 {
        return match (k1, k2) {
            (Kind::Int, Kind::Uint) | (Kind::Uint, Kind::Int) => Ok(as_int(a) < as_int(b)),
            _ => Err(format!(
                "incompatible types for comparison: {} and {}",
                a.type_name(),
                b.type_name()
            )),
        };
    }
    Ok(match (a, b) {
        (Value::Bool(_), _) => return Err("invalid type for comparison".into()),
        (Value::Float(x), Value::Float(y)) => x < y,
        (Value::Str(x), Value::Str(y)) => x < y,
        _ => as_int(a) < as_int(b),
    })
}
