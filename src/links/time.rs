//! Go's `time.Time`, in UTC, with the methods a destination template may call. Go layouts
//! ("2006-01-02") are formatted the way Go formats them.

const LONG_DAYS: [&str; 7] = [
    "Sunday",
    "Monday",
    "Tuesday",
    "Wednesday",
    "Thursday",
    "Friday",
    "Saturday",
];
const LONG_MONTHS: [&str; 12] = [
    "January",
    "February",
    "March",
    "April",
    "May",
    "June",
    "July",
    "August",
    "September",
    "October",
    "November",
    "December",
];

/// A moment in UTC, to the nanosecond.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub struct Time {
    seconds: i64,
    nanos: u32,
}

/// A calendar date and clock time in UTC.
struct Civil {
    year: i64,
    month: u32,
    day: u32,
    hour: u32,
    minute: u32,
    second: u32,
}

impl Time {
    pub const fn from_unix(seconds: i64, nanos: u32) -> Self {
        Self { seconds, nanos }
    }

    pub const fn unix(self) -> i64 {
        self.seconds
    }

    pub const fn nanosecond(self) -> u32 {
        self.nanos
    }

    fn days(self) -> i64 {
        self.seconds.div_euclid(86_400)
    }

    fn civil(self) -> Civil {
        let (year, month, day) = civil_from_days(self.days());
        let clock = self.seconds.rem_euclid(86_400);

        Civil {
            year,
            month,
            day,
            hour: (clock / 3600) as u32,
            minute: (clock % 3600 / 60) as u32,
            second: (clock % 60) as u32,
        }
    }

    pub fn year(self) -> i64 {
        self.civil().year
    }

    /// The month, 1 to 12.
    pub fn month(self) -> u32 {
        self.civil().month
    }

    pub fn day(self) -> u32 {
        self.civil().day
    }

    pub fn hour(self) -> u32 {
        self.civil().hour
    }

    pub fn minute(self) -> u32 {
        self.civil().minute
    }

    pub fn second(self) -> u32 {
        self.civil().second
    }

    /// The day of the week, 0 for Sunday.
    pub fn weekday(self) -> u32 {
        (self.days() + 4).rem_euclid(7) as u32
    }

    /// The day of the year, 1 to 366.
    pub fn year_day(self) -> u32 {
        let year = self.year();
        (self.days() - days_from_civil(year, 1, 1)) as u32 + 1
    }

    /// Go's `Time.AddDate`: the date normalized the way Go normalizes it (October 32 is November 1).
    pub fn add_date(self, years: i64, months: i64, days: i64) -> Self {
        let civil = self.civil();
        let total_months = civil.year * 12 + i64::from(civil.month) - 1 + years * 12 + months;
        let (year, month) = (total_months.div_euclid(12), total_months.rem_euclid(12) + 1);
        let day = days_from_civil(year, month as u32, 1) + i64::from(civil.day) - 1 + days;
        let clock = self.seconds.rem_euclid(86_400);

        Self::from_unix(day * 86_400 + clock, self.nanos)
    }

    pub fn month_name(self) -> &'static str {
        LONG_MONTHS[self.month() as usize - 1]
    }

    pub fn weekday_name(self) -> &'static str {
        LONG_DAYS[self.weekday() as usize]
    }

    /// Go's `Time.String`.
    pub fn go_string(self) -> String {
        self.format("2006-01-02 15:04:05.999999999 -0700 MST")
    }

    /// Go's `Time.Format`.
    pub fn format(self, layout: &str) -> String {
        let civil = self.civil();
        let mut out = String::new();
        let mut layout = layout;
        while !layout.is_empty() {
            let (prefix, std, suffix) = next_chunk(layout);
            out.push_str(prefix);
            let Some(std) = std else { break };
            layout = suffix;
            match std {
                Std::Year => out.push_str(&pad(civil.year.abs() % 100, 2)),
                Std::LongYear => out.push_str(&pad(civil.year, 4)),
                Std::Month => out.push_str(&LONG_MONTHS[civil.month as usize - 1][..3]),
                Std::LongMonth => out.push_str(LONG_MONTHS[civil.month as usize - 1]),
                Std::NumMonth => out.push_str(&pad(civil.month.into(), 0)),
                Std::ZeroMonth => out.push_str(&pad(civil.month.into(), 2)),
                Std::WeekDay => out.push_str(&self.weekday_name()[..3]),
                Std::LongWeekDay => out.push_str(self.weekday_name()),
                Std::Day => out.push_str(&pad(civil.day.into(), 0)),
                Std::UnderDay => {
                    if civil.day < 10 {
                        out.push(' ');
                    }
                    out.push_str(&pad(civil.day.into(), 0));
                }
                Std::ZeroDay => out.push_str(&pad(civil.day.into(), 2)),
                Std::UnderYearDay => {
                    let yday = self.year_day();
                    if yday < 100 {
                        out.push(' ');
                        if yday < 10 {
                            out.push(' ');
                        }
                    }
                    out.push_str(&pad(yday.into(), 0));
                }
                Std::ZeroYearDay => out.push_str(&pad(self.year_day().into(), 3)),
                Std::Hour => out.push_str(&pad(civil.hour.into(), 2)),
                Std::Hour12 => out.push_str(&pad(hour12(civil.hour), 0)),
                Std::ZeroHour12 => out.push_str(&pad(hour12(civil.hour), 2)),
                Std::Minute => out.push_str(&pad(civil.minute.into(), 0)),
                Std::ZeroMinute => out.push_str(&pad(civil.minute.into(), 2)),
                Std::Second => out.push_str(&pad(civil.second.into(), 0)),
                Std::ZeroSecond => out.push_str(&pad(civil.second.into(), 2)),
                Std::Pm => out.push_str(if civil.hour >= 12 { "PM" } else { "AM" }),
                Std::LowerPm => out.push_str(if civil.hour >= 12 { "pm" } else { "am" }),
                Std::Zone(zone) => out.push_str(zone.utc()),
                Std::Tz => out.push_str("UTC"),
                Std::Fraction {
                    digits,
                    trim,
                    separator,
                } => {
                    out.push_str(&fraction(self.nanos, digits, trim, separator));
                }
            }
        }

        out
    }
}

#[derive(Clone, Copy)]
enum Zone {
    Iso8601,
    Iso8601Seconds,
    Iso8601Short,
    Iso8601Colon,
    Iso8601ColonSeconds,
    Num,
    NumSeconds,
    NumShort,
    NumColon,
    NumColonSeconds,
}

impl Zone {
    /// The zone in UTC: ISO 8601 layouts print `Z`, numeric ones a zero offset.
    const fn utc(self) -> &'static str {
        match self {
            Self::Iso8601
            | Self::Iso8601Seconds
            | Self::Iso8601Short
            | Self::Iso8601Colon
            | Self::Iso8601ColonSeconds => "Z",
            Self::Num => "+0000",
            Self::NumSeconds => "+000000",
            Self::NumShort => "+00",
            Self::NumColon => "+00:00",
            Self::NumColonSeconds => "+00:00:00",
        }
    }
}

#[derive(Clone, Copy)]
enum Std {
    LongMonth,
    Month,
    NumMonth,
    ZeroMonth,
    LongWeekDay,
    WeekDay,
    Day,
    UnderDay,
    ZeroDay,
    UnderYearDay,
    ZeroYearDay,
    Hour,
    Hour12,
    ZeroHour12,
    Minute,
    ZeroMinute,
    Second,
    ZeroSecond,
    LongYear,
    Year,
    Pm,
    LowerPm,
    Tz,
    Zone(Zone),
    Fraction { digits: usize, trim: bool, separator: char },
}

fn starts_with_lower(s: &str) -> bool {
    s.bytes().next().is_some_and(|c| c.is_ascii_lowercase())
}

/// Go's `nextStdChunk`: the text before the next layout element, the element, and the rest.
fn next_chunk(layout: &str) -> (&str, Option<Std>, &str) {
    let bytes = layout.as_bytes();
    let at = |i: usize, s: &str| layout.get(i..i + s.len()) == Some(s);
    for i in 0..bytes.len() {
        let chunk = |std: Std, len: usize| (&layout[..i], Some(std), &layout[i + len..]);
        match bytes[i] {
            b'J' if at(i, "Jan") => {
                if at(i, "January") {
                    return chunk(Std::LongMonth, 7);
                }
                if !starts_with_lower(&layout[i + 3..]) {
                    return chunk(Std::Month, 3);
                }
            }
            b'M' => {
                if at(i, "Mon") {
                    if at(i, "Monday") {
                        return chunk(Std::LongWeekDay, 6);
                    }
                    if !starts_with_lower(&layout[i + 3..]) {
                        return chunk(Std::WeekDay, 3);
                    }
                }
                if at(i, "MST") {
                    return chunk(Std::Tz, 3);
                }
            }
            b'0' => {
                if let Some(&next) = bytes.get(i + 1)
                    && (b'1'..=b'6').contains(&next)
                {
                    let std = [
                        Std::ZeroMonth,
                        Std::ZeroDay,
                        Std::ZeroHour12,
                        Std::ZeroMinute,
                        Std::ZeroSecond,
                        Std::Year,
                    ][usize::from(next - b'1')];
                    return chunk(std, 2);
                }
                if at(i, "002") {
                    return chunk(Std::ZeroYearDay, 3);
                }
            }
            b'1' => {
                if at(i, "15") {
                    return chunk(Std::Hour, 2);
                }
                return chunk(Std::NumMonth, 1);
            }
            b'2' => {
                if at(i, "2006") {
                    return chunk(Std::LongYear, 4);
                }
                return chunk(Std::Day, 1);
            }
            b'_' => {
                if bytes.get(i + 1) == Some(&b'2') {
                    if at(i + 1, "2006") {
                        return (&layout[..=i], Some(Std::LongYear), &layout[i + 5..]);
                    }
                    return chunk(Std::UnderDay, 2);
                }
                if at(i, "__2") {
                    return chunk(Std::UnderYearDay, 3);
                }
            }
            b'3' => return chunk(Std::Hour12, 1),
            b'4' => return chunk(Std::Minute, 1),
            b'5' => return chunk(Std::Second, 1),
            b'P' if at(i, "PM") => return chunk(Std::Pm, 2),
            b'p' if at(i, "pm") => return chunk(Std::LowerPm, 2),
            b'-' => {
                for (text, zone) in [
                    ("-070000", Zone::NumSeconds),
                    ("-07:00:00", Zone::NumColonSeconds),
                    ("-0700", Zone::Num),
                    ("-07:00", Zone::NumColon),
                    ("-07", Zone::NumShort),
                ] {
                    if at(i, text) {
                        return chunk(Std::Zone(zone), text.len());
                    }
                }
            }
            b'Z' => {
                for (text, zone) in [
                    ("Z070000", Zone::Iso8601Seconds),
                    ("Z07:00:00", Zone::Iso8601ColonSeconds),
                    ("Z0700", Zone::Iso8601),
                    ("Z07:00", Zone::Iso8601Colon),
                    ("Z07", Zone::Iso8601Short),
                ] {
                    if at(i, text) {
                        return chunk(Std::Zone(zone), text.len());
                    }
                }
            }
            separator @ (b'.' | b',') => {
                if let Some(&digit) = bytes.get(i + 1)
                    && (digit == b'0' || digit == b'9')
                {
                    let mut j = i + 1;
                    while bytes.get(j) == Some(&digit) {
                        j += 1;
                    }
                    if !bytes.get(j).is_some_and(u8::is_ascii_digit) {
                        let std = Std::Fraction {
                            digits: j - (i + 1),
                            trim: digit == b'9',
                            separator: separator as char,
                        };
                        return (&layout[..i], Some(std), &layout[j..]);
                    }
                }
            }
            _ => {}
        }
    }

    (layout, None, "")
}

fn hour12(hour: u32) -> i64 {
    match hour % 12 {
        0 => 12,
        hour => hour.into(),
    }
}

/// Go's `appendInt`: zero-padded to `width`, with a sign for negatives.
fn pad(value: i64, width: usize) -> String {
    let digits = value.unsigned_abs().to_string();
    let sign = if value < 0 { "-" } else { "" };

    format!("{sign}{digits:0>width$}")
}

fn fraction(nanos: u32, digits: usize, trim: bool, separator: char) -> String {
    if trim && (digits == 0 || nanos == 0) {
        return String::new();
    }
    let all = format!("{nanos:09}");
    let mut out = format!("{separator}{}", &all[..digits.min(9)]);
    if trim {
        let kept = out.trim_end_matches('0').trim_end_matches(separator).len();
        out.truncate(kept);
    }

    out
}

/// Days since 1970-01-01 of a proleptic Gregorian date (Howard Hinnant's algorithm).
fn days_from_civil(year: i64, month: u32, day: u32) -> i64 {
    let year = if month <= 2 { year - 1 } else { year };
    let era = year.div_euclid(400);
    let year_of_era = year - era * 400;
    let month = i64::from(month);
    let day_of_year = (153 * (if month > 2 { month - 3 } else { month + 9 }) + 2) / 5 + i64::from(day) - 1;
    let day_of_era = year_of_era * 365 + year_of_era / 4 - year_of_era / 100 + day_of_year;

    era * 146_097 + day_of_era - 719_468
}

fn civil_from_days(days: i64) -> (i64, u32, u32) {
    let days = days + 719_468;
    let era = days.div_euclid(146_097);
    let day_of_era = days - era * 146_097;
    let year_of_era = (day_of_era - day_of_era / 1460 + day_of_era / 36_524 - day_of_era / 146_096) / 365;
    let day_of_year = day_of_era - (365 * year_of_era + year_of_era / 4 - year_of_era / 100);
    let month_index = (5 * day_of_year + 2) / 153;
    let day = (day_of_year - (153 * month_index + 2) / 5 + 1) as u32;
    let month = if month_index < 10 {
        month_index + 3
    } else {
        month_index - 9
    } as u32;
    let year = year_of_era + era * 400 + i64::from(month <= 2);

    (year, month, day)
}
