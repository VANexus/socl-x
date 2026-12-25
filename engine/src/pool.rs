use bytes::{Bytes, BytesMut};
use socket2::{SockRef, TcpKeepalive};
use std::time::Duration;
use thiserror::Error;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::TcpStream;
use url::Url;

#[derive(Debug, Clone)]
pub struct HttpTarget {
    pub host: String,
    pub port: u16,
    pub host_header: String,
    pub base_path: String,
}

pub fn parse_http_target(raw: &str) -> Result<HttpTarget, String> {
    let url = Url::parse(raw).map_err(|e| e.to_string())?;
    let host = url
        .host_str()
        .ok_or_else(|| "missing host".to_string())?
        .to_string();
    let port = url.port_or_known_default().unwrap_or(80);
    let host_header = if (url.scheme() == "http" && port == 80)
        || (url.scheme() == "https" && port == 443)
    {
        host.clone()
    } else {
        format!("{host}:{port}")
    };
    let base_path = url.path().trim_end_matches('/').to_string();
    Ok(HttpTarget {
        host,
        port,
        host_header,
        base_path,
    })
}

pub fn bake_request(
    target: &HttpTarget,
    endpoint: &str,
    class_id: &str,
    jsessionid: &str,
) -> Bytes {
    let path = if target.base_path.is_empty() {
        format!("/xsxkkc/{endpoint}?jx0404id={class_id}&xkzy=&trjf=&cxxdlx=1")
    } else {
        format!(
            "{}/xsxkkc/{endpoint}?jx0404id={class_id}&xkzy=&trjf=&cxxdlx=1",
            target.base_path
        )
    };
    let referer_page = match endpoint {
        "xxxkOper" => "comeInXxxk",
        "ggxxkxkOper" => "comeInGgxxkxk",
        "bxqjhxkOper" => "comeInBxqjhxk",
        "knjxkOper" => "comeInKnjxk",
        _ => "comeInBxxk",
    };
    let referer_path = if target.base_path.is_empty() {
        format!("/xsxkkc/{referer_page}")
    } else {
        format!("{}/xsxkkc/{referer_page}", target.base_path)
    };
    let mut buf = BytesMut::with_capacity(384);
    let raw = format!(
        "GET {path} HTTP/1.1\r\n\
         Host: {}\r\n\
         Cookie: JSESSIONID={jsessionid}\r\n\
         Referer: http://{}{referer_path}\r\n\
         User-Agent: Mozilla/5.0\r\n\
         Accept: application/json, text/plain, */*\r\n\
         Accept-Encoding: identity\r\n\
         Connection: keep-alive\r\n\r\n",
        target.host_header, target.host_header
    );
    buf.extend_from_slice(raw.as_bytes());
    buf.freeze()
}

#[derive(Debug, Clone)]
pub struct RawHttpResponse {
    pub status_code: u16,
    pub body: String,
    pub close_conn: bool,
}

#[derive(Debug, Error)]
pub enum PoolError {
    #[error("io error: {0}")]
    Io(#[from] std::io::Error),
    #[error("invalid http response: {0}")]
    Protocol(String),
    #[error("timeout")]
    Timeout,
}

pub struct RawHttpConn {
    target: HttpTarget,
    stream: Option<TcpStream>,
    read_buf: Vec<u8>,
}

impl RawHttpConn {
    pub fn new(target: HttpTarget) -> Self {
        Self {
            target,
            stream: None,
            read_buf: Vec::with_capacity(8192),
        }
    }

    pub async fn warm_up(&mut self) -> Result<(), PoolError> {
        if self.stream.is_some() {
            return Ok(());
        }
        let stream = TcpStream::connect((self.target.host.as_str(), self.target.port)).await?;
        let _ = stream.set_nodelay(true);
        let sock_ref = SockRef::from(&stream);
        let ka = TcpKeepalive::new()
            .with_time(Duration::from_secs(30))
            .with_interval(Duration::from_secs(10));
        let _ = sock_ref.set_tcp_keepalive(&ka);
        self.stream = Some(stream);
        Ok(())
    }

    pub async fn send_baked(&mut self, frame: &Bytes) -> Result<RawHttpResponse, PoolError> {
        match self.send_once(frame).await {
            Ok(resp) => {
                if resp.close_conn {
                    self.stream = None;
                }
                Ok(resp)
            }
            Err(_) => {
                self.stream = None;
                self.read_buf.clear();
                self.warm_up().await?;
                let resp = self.send_once(frame).await?;
                if resp.close_conn {
                    self.stream = None;
                }
                Ok(resp)
            }
        }
    }

    async fn send_once(&mut self, frame: &Bytes) -> Result<RawHttpResponse, PoolError> {
        self.warm_up().await?;
        let stream = self.stream.as_mut().unwrap();
        stream.write_all(frame).await?;

        self.read_buf.clear();
        let mut tmp = [0u8; 4096];
        let header_end = loop {
            let n = tokio::time::timeout(Duration::from_secs(6), stream.read(&mut tmp))
                .await
                .map_err(|_| PoolError::Timeout)??;
            if n == 0 {
                return Err(PoolError::Io(std::io::Error::new(
                    std::io::ErrorKind::UnexpectedEof,
                    "eof before headers",
                )));
            }
            self.read_buf.extend_from_slice(&tmp[..n]);
            if let Some(pos) = self
                .read_buf
                .windows(4)
                .position(|w| w == b"\r\n\r\n")
                .map(|p| p + 4)
            {
                break pos;
            }
            if self.read_buf.len() > 64 * 1024 {
                return Err(PoolError::Protocol("headers too large".into()));
            }
        };

        let header_str = String::from_utf8_lossy(&self.read_buf[..header_end]).into_owned();
        let status_code = parse_status_code(&header_str)?;
        let mut content_length: Option<usize> = None;
        let mut is_chunked = false;
        let mut close_conn = false;

        for line in header_str.lines().skip(1) {
            if let Some((k, v)) = line.split_once(':') {
                let k = k.trim().to_ascii_lowercase();
                let v = v.trim();
                match k.as_str() {
                    "content-length" => content_length = v.parse().ok(),
                    "transfer-encoding" if v.to_ascii_lowercase().contains("chunked") => {
                        is_chunked = true
                    }
                    "connection" if v.eq_ignore_ascii_case("close") => close_conn = true,
                    _ => {}
                }
            }
        }

        let body_bytes = if let Some(len) = content_length {
            while self.read_buf.len() < header_end + len {
                let n = tokio::time::timeout(Duration::from_secs(6), stream.read(&mut tmp))
                    .await
                    .map_err(|_| PoolError::Timeout)??;
                if n == 0 {
                    break;
                }
                self.read_buf.extend_from_slice(&tmp[..n]);
            }
            let end = (header_end + len).min(self.read_buf.len());
            self.read_buf[header_end..end].to_vec()
        } else if is_chunked {
            loop {
                if self.read_buf[header_end..].windows(5).any(|w| w == b"0\r\n\r\n") {
                    break;
                }
                let n = tokio::time::timeout(Duration::from_secs(6), stream.read(&mut tmp))
                    .await
                    .map_err(|_| PoolError::Timeout)??;
                if n == 0 {
                    break;
                }
                self.read_buf.extend_from_slice(&tmp[..n]);
            }
            decode_chunked(&self.read_buf[header_end..])
        } else if close_conn {
            loop {
                let n = tokio::time::timeout(Duration::from_secs(6), stream.read(&mut tmp))
                    .await
                    .map_err(|_| PoolError::Timeout)??;
                if n == 0 {
                    break;
                }
                self.read_buf.extend_from_slice(&tmp[..n]);
            }
            self.read_buf[header_end..].to_vec()
        } else {
            self.read_buf[header_end..].to_vec()
        };

        Ok(RawHttpResponse {
            status_code,
            body: String::from_utf8_lossy(&body_bytes).into_owned(),
            close_conn,
        })
    }
}

fn parse_status_code(headers: &str) -> Result<u16, PoolError> {
    let first = headers
        .lines()
        .next()
        .ok_or_else(|| PoolError::Protocol("empty status line".into()))?;
    let mut parts = first.split_whitespace();
    let _ver = parts.next();
    let code = parts
        .next()
        .ok_or_else(|| PoolError::Protocol("missing status code".into()))?;
    code.parse()
        .map_err(|_| PoolError::Protocol(format!("bad status code: {code}")))
}

fn decode_chunked(data: &[u8]) -> Vec<u8> {
    let mut out = Vec::new();
    let mut pos = 0usize;
    while pos < data.len() {
        let Some(rel_end) = data[pos..].windows(2).position(|w| w == b"\r\n") else {
            break;
        };
        let size_str = String::from_utf8_lossy(&data[pos..pos + rel_end]);
        let size_hex = size_str.split(';').next().unwrap_or("").trim();
        let Ok(chunk_len) = usize::from_str_radix(size_hex, 16) else {
            break;
        };
        if chunk_len == 0 {
            break;
        }
        let start = pos + rel_end + 2;
        let end = (start + chunk_len).min(data.len());
        out.extend_from_slice(&data[start..end]);
        pos = end + 2;
    }
    out
}
