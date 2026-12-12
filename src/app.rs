//! Ties the pieces together: credentials → provider → selection → output.

use std::io::Write;
use std::rc::Rc;

use crate::albums::{self, Album};
use crate::catalog::{DEFAULT_COUNTRY, Service};
use crate::cli::{Cli, Format};
use crate::clipboard::{self, Clipboard};
use crate::credentials::{Credentials, Sources};
use crate::error::{Error, Result};
use crate::http::{Client, RetryPolicy};
use crate::link::Link;
use crate::output::{self, AlbumReport, Report};
use crate::progress::Progress;
use crate::providers::{Endpoints, Query, spotify, tidal};

/// Everything a run needs from its environment.
#[derive(Clone, Debug)]
pub struct Config {
    /// Credentials, and the default catalog country (`COVERS_COUNTRY`).
    pub credentials: Sources,
    pub spotify: Endpoints,
    pub tidal: Endpoints,
    pub retry: RetryPolicy,
    /// Where `--copy` puts the output.
    pub clipboard: Rc<dyn Clipboard>,
}

impl Config {
    /// The real services, with credentials from the standard places.
    pub fn standard() -> Result<Self> {
        Ok(Self {
            credentials: Sources::standard()?,
            spotify: Endpoints::spotify(),
            tidal: Endpoints::tidal(),
            retry: RetryPolicy::default(),
            clipboard: Rc::new(clipboard::System::standard()),
        })
    }
}

/// Looks up `cli.link` and writes the result on `out`: an artist's albums, or an
/// album's cover link. The summary and progress go to `err` and `progress`.
/// With `--copy`, the result goes to the clipboard instead, and `err` says so.
///
/// The catalog country is `--country`, else `COVERS_COUNTRY`, else the US.
pub fn run(
    cli: &Cli,
    config: &Config,
    out: &mut dyn Write,
    err: &mut dyn Write,
    progress: &dyn Progress,
) -> Result<()> {
    let country = match &cli.country {
        Some(country) => country.clone(),
        None => config
            .credentials
            .country()?
            .unwrap_or_else(|| DEFAULT_COUNTRY.to_owned()),
    };
    let service = cli.link.service();
    let credentials = config.credentials.credentials(service)?;
    let progress = if cli.quiet { &() } else { progress };
    let client = Client::new(service, config.retry, progress);

    progress.start(service);
    let fetched = fetch(cli, config, &client, &credentials, country);
    progress.finish();

    let fetched = fetched?;
    if cli.copy {
        return copy(cli, config.clipboard.as_ref(), &fetched, err);
    }
    if let (Fetched::Artist(report), Format::Text) = (&fetched, cli.output_format()) {
        if !cli.quiet {
            output::write_summary(err, report)?;
            if !report.albums.is_empty() {
                writeln!(err)?;
            }
            err.flush()?;
        }
    }
    write_result(out, &fetched, cli.output_format())?;
    out.flush()?;
    Ok(())
}

/// Writes what goes on stdout, or on the clipboard with `--copy`.
fn write_result(out: &mut dyn Write, fetched: &Fetched, format: Format) -> Result<()> {
    match (fetched, format) {
        (Fetched::Artist(report), Format::Text) => output::write_text(out, report)?,
        (Fetched::Artist(report), Format::Json) => output::write_json(out, report)?,
        (Fetched::Album(report), Format::Text) => output::write_cover(out, report)?,
        (Fetched::Album(report), Format::Json) => output::write_json(out, report)?,
    }
    Ok(())
}

/// `--copy`: puts what would be printed on the clipboard, without colors, and
/// says what it holds. When an artist has no albums, the clipboard keeps what
/// it had, and the summary explains why.
fn copy(
    cli: &Cli,
    clipboard: &dyn Clipboard,
    fetched: &Fetched,
    err: &mut dyn Write,
) -> Result<()> {
    let format = cli.output_format();
    if let Fetched::Artist(report) = fetched {
        if report.albums.is_empty() {
            if !cli.quiet {
                output::write_summary(err, report)?;
            }
            return Ok(());
        }
    }

    let mut text = anstream::StripStream::new(Vec::new());
    write_result(&mut text, fetched, format)?;
    clipboard.copy(&String::from_utf8_lossy(&text.into_inner()))?;

    if !cli.quiet {
        match fetched {
            Fetched::Artist(report) => output::write_copied(err, report)?,
            Fetched::Album(report) => output::write_copied_album(err, report, format)?,
        }
        err.flush()?;
    }
    Ok(())
}

/// What a link led to.
enum Fetched {
    Artist(Report),
    Album(AlbumReport),
}

fn fetch(
    cli: &Cli,
    config: &Config,
    client: &Client<'_>,
    credentials: &Credentials,
    country: String,
) -> Result<Fetched> {
    match &cli.link {
        Link::Artist { service, id } => {
            let include = cli.include();
            let query = Query {
                artist_id: id,
                country: &country,
                include,
            };
            let catalog = match service {
                Service::Spotify => {
                    spotify::fetch_catalog(client, &config.spotify, credentials, query)
                }
                Service::Tidal => tidal::fetch_catalog(client, &config.tidal, credentials, query),
            }?;
            Ok(Fetched::Artist(Report {
                service: *service,
                country,
                artist: catalog.artist,
                include,
                albums: albums::select(catalog.releases, include),
            }))
        }
        Link::TidalAlbum { id } => {
            let release = tidal::fetch_album(client, &config.tidal, credentials, id, &country)?;
            let album = Album::from_release(release).ok_or_else(|| Error::NoCoverArt {
                service: Service::Tidal,
                id: id.clone(),
            })?;
            Ok(Fetched::Album(AlbumReport {
                service: Service::Tidal,
                country,
                album,
            }))
        }
    }
}
