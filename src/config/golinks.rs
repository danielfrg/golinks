use laravel::config::Section;

/// The app's own settings.
#[derive(Debug, Clone, Section)]
pub struct Golinks {
    /// Serve links without changing them: no create, update, delete or import, and MCP has no
    /// write tools. Accepts the same values as Go's `strconv.ParseBool`.
    #[env("GOLINKS_READONLY", default = "false")]
    pub readonly: String,

    /// Other hostnames the app is reached at besides the one in `APP_URL`, separated by commas.
    /// MCP does not answer on them.
    #[env("GOLINKS_TRUSTED_HOSTS", default = "")]
    pub trusted_hosts: String,

    /// Hostnames the MCP endpoint answers to besides localhost, separated by commas.
    #[env("GOLINKS_MCP_ALLOWED_HOSTS", default = "")]
    pub mcp_allowed_hosts: String,
}

impl Golinks {
    /// Whether the app is read-only, or why `GOLINKS_READONLY` is invalid.
    pub fn is_read_only(&self) -> Result<bool, String> {
        match self.readonly.trim() {
            "" | "0" | "f" | "F" | "false" | "FALSE" | "False" => Ok(false),
            "1" | "t" | "T" | "true" | "TRUE" | "True" => Ok(true),
            other => Err(format!("GOLINKS_READONLY: invalid boolean {other:?}")),
        }
    }

    /// Whether the MCP endpoint answers a request made to `host`.
    pub fn allows_mcp_host(&self, host: &str) -> bool {
        ["localhost", "127.0.0.1", "::1"].contains(&host) || self.mcp_hosts().any(|allowed| allowed == host)
    }

    /// The hosts of `GOLINKS_MCP_ALLOWED_HOSTS`, lowercased and without IPv6 brackets.
    pub fn mcp_hosts(&self) -> impl Iterator<Item = String> {
        hosts(&self.mcp_allowed_hosts).map(|host| host.trim_matches(['[', ']']).to_owned())
    }

    /// The extra hosts of `GOLINKS_TRUSTED_HOSTS`, as written.
    pub fn extra_hosts(&self) -> impl Iterator<Item = String> {
        hosts(&self.trusted_hosts)
    }
}

fn hosts(list: &str) -> impl Iterator<Item = String> {
    list.split(',')
        .map(|host| host.trim().to_lowercase())
        .filter(|host| !host.is_empty())
}
