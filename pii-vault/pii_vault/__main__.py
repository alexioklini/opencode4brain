"""python -m pii_vault [--host 0.0.0.0] [--port 8765]"""
import argparse

import uvicorn

from .app import create_app


def main() -> None:
    parser = argparse.ArgumentParser(description="PII vault service")
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=8765)
    args = parser.parse_args()
    # One server process on purpose: the caches and the SQLite connections live in it. Detection
    # runs in worker processes it starts (workers.py).
    uvicorn.run(create_app(), host=args.host, port=args.port, workers=1, log_level="warning", access_log=False)


if __name__ == "__main__":
    main()
