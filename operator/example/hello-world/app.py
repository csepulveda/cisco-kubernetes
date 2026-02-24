"""Flask app that demonstrates cross-VLAN connectivity to PostgreSQL."""
import json
import os
import time
import subprocess
import psycopg2
from flask import Flask, jsonify, Response

app = Flask(__name__)

DB_HOST = os.environ.get("DB_HOST", "172.16.20.50")
DB_PORT = os.environ.get("DB_PORT", "5432")
DB_USER = os.environ.get("DB_USER", "postgres")
DB_PASSWORD = os.environ.get("DB_PASSWORD", "postgres")
DB_NAME = os.environ.get("DB_NAME", "hellodb")
POD_NAME = os.environ.get("HOSTNAME", "unknown")


def get_db_connection():
    return psycopg2.connect(
        host=DB_HOST,
        port=DB_PORT,
        user=DB_USER,
        password=DB_PASSWORD,
        dbname=DB_NAME,
        connect_timeout=3,
    )


def get_net1_ip():
    try:
        result = subprocess.run(
            ["ip", "-4", "-o", "addr", "show", "net1"],
            capture_output=True, text=True, timeout=5,
        )
        if result.returncode == 0 and result.stdout.strip():
            return result.stdout.strip().split("inet ")[1].split("/")[0]
    except Exception:
        pass
    return "unknown"


def ensure_table(conn):
    cur = conn.cursor()
    cur.execute("""
        CREATE TABLE IF NOT EXISTS messages (
            id SERIAL PRIMARY KEY,
            content TEXT NOT NULL,
            created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
        )
    """)
    conn.commit()
    cur.close()


def get_status():
    net1_ip = get_net1_ip()
    db_reachable = False
    db_error = None
    latency_ms = None
    try:
        t0 = time.time()
        conn = get_db_connection()
        latency_ms = round((time.time() - t0) * 1000, 1)
        conn.close()
        db_reachable = True
    except Exception as e:
        db_error = str(e).split("\n")[0]
    return {
        "pod": POD_NAME,
        "net1_ip": net1_ip,
        "db_host": DB_HOST,
        "db_reachable": db_reachable,
        "db_error": db_error,
        "latency_ms": latency_ms,
        "timestamp": time.strftime("%H:%M:%S"),
    }


HTML_PAGE = """<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<title>VLAN Demo — {pod}</title>
<style>
  body {{ font-family: monospace; background: #1a1a2e; color: #e0e0e0; margin: 2em; }}
  h1 {{ color: #0ff; font-size: 1.4em; }}
  .status {{ font-size: 1.6em; padding: 0.4em 0.8em; border-radius: 8px; display: inline-block; margin: 0.5em 0; }}
  .ok {{ background: #0a3d0a; color: #4f4; border: 2px solid #4f4; }}
  .fail {{ background: #3d0a0a; color: #f44; border: 2px solid #f44; }}
  pre {{ background: #16213e; padding: 1em; border-radius: 8px; overflow-x: auto; font-size: 0.95em; }}
  .meta {{ color: #888; font-size: 0.85em; }}
</style>
</head>
<body>
<h1>Cisco VLAN Segmentation Demo</h1>
<div id="badge" class="status">loading...</div>
<pre id="json">loading...</pre>
<p class="meta">Auto-refresh: 1s | <span id="ts"></span></p>
<script>
async function poll() {{
  try {{
    const r = await fetch('/api/status');
    const d = await r.json();
    const ok = d.db_reachable;
    document.getElementById('badge').className = 'status ' + (ok ? 'ok' : 'fail');
    document.getElementById('badge').textContent = ok
      ? 'DB REACHABLE (' + d.latency_ms + ' ms)'
      : 'DB UNREACHABLE';
    document.getElementById('json').textContent = JSON.stringify(d, null, 2);
    document.getElementById('ts').textContent = 'Last update: ' + d.timestamp;
  }} catch(e) {{
    document.getElementById('badge').className = 'status fail';
    document.getElementById('badge').textContent = 'FETCH ERROR';
  }}
}}
poll();
setInterval(poll, 1000);
</script>
</body>
</html>"""


@app.route("/")
def index():
    return Response(HTML_PAGE.format(pod=POD_NAME), content_type="text/html")


@app.route("/api/status")
def api_status():
    return jsonify(get_status())


@app.route("/db")
def db_test():
    try:
        conn = get_db_connection()
        ensure_table(conn)
        cur = conn.cursor()
        cur.execute(
            "INSERT INTO messages (content) VALUES (%s) RETURNING id, created_at",
            (f"Hello from {get_net1_ip()} at {time.strftime('%H:%M:%S')}",),
        )
        row = cur.fetchone()
        new_id, created_at = row[0], row[1].isoformat()
        conn.commit()
        cur.execute("SELECT id, content, created_at FROM messages ORDER BY id DESC LIMIT 10")
        messages = [
            {"id": r[0], "content": r[1], "created_at": r[2].isoformat()}
            for r in cur.fetchall()
        ]
        cur.close()
        conn.close()
        return jsonify({
            "status": "SUCCESS",
            "inserted": {"id": new_id, "created_at": created_at},
            "recent_messages": messages,
        })
    except Exception as e:
        return jsonify({"status": "ERROR", "error": str(e)}), 500


@app.route("/health")
def health():
    return jsonify({"status": "ok"})


if __name__ == "__main__":
    print(f"Starting Flask app (DB target: {DB_HOST}:{DB_PORT}/{DB_NAME})")
    app.run(host="0.0.0.0", port=8080)
