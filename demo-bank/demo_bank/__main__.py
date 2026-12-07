"""python -m demo_bank serve [--host 127.0.0.1] [--port 8770]   run the service
python -m demo_bank build [--ordner ~/.demo-bank]              build the base data anew (service stopped)
"""
from __future__ import annotations

import argparse
import functools
import sys
from pathlib import Path

from . import __version__, daten
from .server import heim, starte


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="demo_bank", description="Demo-Bank " + __version__)
    sub = parser.add_subparsers(dest="befehl", required=True)
    serve = sub.add_parser("serve", help="run the service")
    serve.add_argument("--host", default="127.0.0.1")
    serve.add_argument("--port", type=int, default=8770)
    build = sub.add_parser("build", help="build the base data anew and throw the live data away (stop the service first)")
    build.add_argument("--ordner", type=Path, default=None)
    args = parser.parse_args(argv)
    if args.befehl == "build":
        ordner = args.ordner or heim()
        daten.baue_basis(ordner / "basis.sqlite")
        for name in ("bank.sqlite", "bank.sqlite-wal", "bank.sqlite-shm"):
            (ordner / name).unlink(missing_ok=True)
        print(f"Base data built: {ordner / 'basis.sqlite'}")
        return 0
    melde = functools.partial(print, flush=True)
    server, dienst = starte(args.host, args.port, melde=melde)
    melde(f"Demo-Bank {__version__} on {args.host}:{args.port}, data in {dienst.bank.ordner}")
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        dienst.halt.set()
        server.server_close()
    return 0


if __name__ == "__main__":
    sys.exit(main())
