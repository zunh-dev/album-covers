//! `--copy`: putting the output on the system clipboard.
//!
//! The platform's own clipboard tool does the copying (`pbcopy`, `clip`, or
//! `wl-copy`, `xclip` and `xsel`), so the text is still there after `covers`
//! exits. On X11 and Wayland, the clipboard belongs to a running program, and
//! those tools stay in the background to serve it; a clipboard crate would
//! lose the text when `covers` ends.

use std::fmt;
use std::io::{self, Write};
use std::process::{Command, ExitStatus, Stdio};

use crate::error::{Error, Result};

/// Where `--copy` puts the output.
pub trait Clipboard: fmt::Debug {
    /// Replaces the clipboard's contents with `text`.
    fn copy(&self, text: &str) -> Result<()>;
}

/// The system clipboard, through the first of its tools that is installed.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct System {
    tools: Vec<Tool>,
    /// What to do when none of the tools is installed.
    hint: &'static str,
}

impl System {
    /// The tools for the platform `covers` runs on.
    #[must_use]
    pub fn standard() -> Self {
        if cfg!(target_os = "macos") {
            Self {
                // pbcopy reads text in the locale's encoding, which isn't UTF-8 when no
                // locale is set.
                tools: vec![Tool::new("pbcopy", &[]).env("LC_ALL", "en_US.UTF-8")],
                hint: "",
            }
        } else if cfg!(windows) {
            Self {
                // clip reads other text in the console's code page, which garbles
                // accented letters.
                tools: vec![Tool::new("clip", &[]).utf16()],
                hint: "",
            }
        } else {
            Self::unix(std::env::var_os("WAYLAND_DISPLAY").is_some())
        }
    }

    /// Linux and the BSDs: Wayland's tool first in a Wayland session, then the
    /// X11 ones, which also work there (through the X server Wayland runs).
    fn unix(wayland: bool) -> Self {
        let wl_copy = Tool::new("wl-copy", &["--type", "text/plain;charset=utf-8"]);
        let x11 = [
            Tool::new("xclip", &["-selection", "clipboard"]),
            Tool::new("xsel", &["--clipboard", "--input"]),
        ];
        Self {
            tools: wayland.then_some(wl_copy).into_iter().chain(x11).collect(),
            hint: if wayland {
                "Install wl-clipboard or xclip with your package manager."
            } else {
                "Install xclip with your package manager."
            },
        }
    }
}

impl Clipboard for System {
    fn copy(&self, text: &str) -> Result<()> {
        for tool in &self.tools {
            let failed = |reason| Error::Clipboard {
                tool: tool.program.clone(),
                reason,
            };
            match tool.run(text) {
                Ok(status) if status.success() => return Ok(()),
                Ok(status) => return Err(failed(status.to_string())),
                Err(err) if err.kind() == io::ErrorKind::NotFound => {}
                Err(err) => return Err(failed(err.to_string())),
            }
        }
        Err(Error::NoClipboardTool {
            tools: self.tools.iter().map(|tool| tool.program.clone()).collect(),
            hint: self.hint,
        })
    }
}

/// A command that reads text on stdin and puts it on the clipboard.
#[derive(Clone, Debug, PartialEq, Eq)]
struct Tool {
    program: String,
    args: Vec<String>,
    env: Vec<(String, String)>,
    /// UTF-16 (little-endian, with a byte order mark) instead of UTF-8.
    utf16: bool,
}

impl Tool {
    fn new(program: &str, args: &[&str]) -> Self {
        Self {
            program: program.to_owned(),
            args: args.iter().map(|&arg| arg.to_owned()).collect(),
            env: Vec::new(),
            utf16: false,
        }
    }

    fn env(mut self, key: &str, value: &str) -> Self {
        self.env.push((key.to_owned(), value.to_owned()));
        self
    }

    fn utf16(self) -> Self {
        Self {
            utf16: true,
            ..self
        }
    }

    fn encode(&self, text: &str) -> Vec<u8> {
        if self.utf16 {
            [0xFEFF]
                .into_iter()
                .chain(text.encode_utf16())
                .flat_map(u16::to_le_bytes)
                .collect()
        } else {
            text.as_bytes().to_vec()
        }
    }

    /// Runs the tool with `text` on its stdin. Its stdout is discarded: the
    /// X11 and Wayland tools leave a background process that keeps it open.
    fn run(&self, text: &str) -> io::Result<ExitStatus> {
        let mut child = Command::new(&self.program)
            .args(&self.args)
            .envs(self.env.iter().map(|(key, value)| (key, value)))
            .stdin(Stdio::piped())
            .stdout(Stdio::null())
            .spawn()?;
        // Dropping stdin closes the pipe, so the tool knows the text is complete.
        let written = match child.stdin.take() {
            Some(mut stdin) => stdin.write_all(&self.encode(text)),
            None => Ok(()),
        };
        let status = child.wait()?;
        // A tool that failed explains more by its status than by a broken pipe.
        if status.success() {
            written?;
        }
        Ok(status)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn wayland_sessions_try_wl_copy_first() {
        let programs = |system: System| -> Vec<String> {
            system.tools.into_iter().map(|tool| tool.program).collect()
        };
        assert_eq!(programs(System::unix(true)), ["wl-copy", "xclip", "xsel"]);
        assert_eq!(programs(System::unix(false)), ["xclip", "xsel"]);
    }

    #[test]
    fn clip_gets_utf16_with_a_byte_order_mark() {
        assert_eq!(
            Tool::new("clip", &[]).utf16().encode("Rós\n"),
            [0xFF, 0xFE, b'R', 0, b'\xF3', 0, b's', 0, b'\n', 0]
        );
        assert_eq!(Tool::new("pbcopy", &[]).encode("Rós"), "Rós".as_bytes());
    }

    #[test]
    fn missing_tools_are_skipped_and_then_reported() {
        let system = System {
            tools: vec![
                Tool::new("covers-test-no-such-tool-1", &[]),
                Tool::new("covers-test-no-such-tool-2", &[]),
            ],
            hint: "Install one.",
        };
        let err = system.copy("text").unwrap_err();
        assert_eq!(
            err.to_string(),
            "--copy found no clipboard tool: it looked for covers-test-no-such-tool-1 and \
             covers-test-no-such-tool-2\n\
             Install one. Or leave out --copy to print the output instead."
        );
    }

    #[cfg(unix)]
    #[test]
    fn the_first_installed_tool_gets_the_text() {
        let dir = tempfile::tempdir().unwrap();
        let file = dir.path().join("clipboard.txt");
        let system = System {
            tools: vec![
                Tool::new("covers-test-no-such-tool", &[]),
                Tool::new("sh", &["-c", "cat > \"$0\"", file.to_str().unwrap()]),
            ],
            hint: "",
        };
        system.copy("Sigur Rós\n").unwrap();
        assert_eq!(std::fs::read_to_string(file).unwrap(), "Sigur Rós\n");
    }

    #[cfg(unix)]
    #[test]
    fn a_failing_tool_is_reported() {
        let system = System {
            tools: vec![Tool::new("sh", &["-c", "exit 3"])],
            hint: "",
        };
        assert_eq!(
            system.copy("text").unwrap_err().to_string(),
            "couldn't copy to the clipboard: sh failed (exit status: 3)\n\
             Leave out --copy to print the output instead."
        );
    }
}
