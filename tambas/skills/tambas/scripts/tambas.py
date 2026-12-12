"""Read-only access to the TAMBAS core banking system (IBM i) via SQL Server.

Queries TAMBAS through the linked server of the access data (provider IBMDASQL)
with OPENQUERY.

Examples:
  python tambas.py libs
  python tambas.py tables --schema H010DTA --search MW
  python tambas.py columns MWKS --search KTEI
  python tambas.py count MWPS --where "MWPSMWAR = 'B'"
  python tambas.py head MWKS 5
  python tambas.py oq "SELECT COUNT(*) AS N FROM H010DTA.MWKS WHERE MWKSMWAR = 'B'"
  python tambas.py oq @query.sql --csv out.csv

Access data: entered by the user in Brain Agent (Skills -> TAMBAS -> Zugangsdaten), kept on
this device in <config>/skill-zugang/tambas.env, never in the skill's folder. --credentials or
TAMBAS_CREDENTIALS name another file; environment variables (TAMBAS_HOST, TAMBAS_USER, ...) win
over the file. Fields left out take the defaults of zugang.json.
"""
import argparse
import base64
import csv
import json
import os
import re
import sys

SKILL_DIR = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CONFIG_DIR = os.path.dirname(os.path.dirname(SKILL_DIR))  # <config>/skills/tambas -> <config>
DEFAULT_CREDENTIALS = (os.environ.get('TAMBAS_CREDENTIALS')
                       or os.path.join(CONFIG_DIR, 'skill-zugang', 'tambas.env'))
DEFAULT_SCHEMA = 'H010DTA'
NO_ACCESS = ('No access data for TAMBAS. The user enters it in Brain Agent: '
             'Skills -> TAMBAS -> Zugangsdaten. Tell the user; do not look for it elsewhere.')


def field_defaults():
    """The defaults the skill's zugang.json gives (server, port, linked server, driver)."""
    try:
        with open(os.path.join(SKILL_DIR, 'zugang.json'), encoding='utf-8') as fh:
            fields = json.load(fh).get('fields') or []
        return {f['key']: str(f['default']) for f in fields if f.get('key') and f.get('default') not in (None, '')}
    except (OSError, ValueError):
        return {}

IDENT = re.compile(r'^[A-Za-z0-9_$#@]{1,128}$')


def read_env_file(path):
    """Parse KEY=VALUE lines; quotes around values are removed."""
    values = {}
    with open(path, encoding='utf-8') as fh:
        for line in fh:
            line = line.strip()
            if not line or line.startswith('#') or '=' not in line:
                continue
            key, _, value = line.partition('=')
            values[key.strip()] = value.strip().strip('"').strip("'")
    return values


def load_credentials(path):
    """Return (host, port, database, use_windows_auth, username, password)."""
    if not os.path.exists(path):
        sys.exit(NO_ACCESS)
    file_values = read_env_file(path)
    defaults = field_defaults()

    def get(name, default=None):
        return os.environ.get(name) or file_values.get(name) or defaults.get(name) or default

    host = get('TAMBAS_HOST')
    database = get('TAMBAS_DATABASE')
    if not host or not database:
        sys.exit(NO_ACCESS)
    try:
        port = int(get('TAMBAS_PORT', '1433'))
    except ValueError:
        sys.exit('The port in the access data is not a number (Brain Agent: Skills -> TAMBAS -> Zugangsdaten).')

    win_auth = str(get('TAMBAS_USE_WINDOWS_AUTH', '0')).lower() in ('1', 'true', 'yes', 'on')
    username = get('TAMBAS_USER')
    password = get('TAMBAS_PASSWORD')
    if not password and get('TAMBAS_PASSWORD_B64'):
        try:
            password = base64.b64decode(get('TAMBAS_PASSWORD_B64')).decode()
        except Exception as exc:
            sys.exit('TAMBAS_PASSWORD_B64 could not be decoded (%s).'
                     % type(exc).__name__)
    if not win_auth and not (username and password):
        sys.exit(NO_ACCESS)
    return host, port, database, win_auth, username, password, get('TAMBAS_LINKED'), get('TAMBAS_DRIVER')


def connect(creds, driver, timeout):
    try:
        import pyodbc
    except ImportError:
        # The office Python has no pyodbc: the skill brings it for Windows (scripts/vendor).
        vendor = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'vendor', 'win_amd64')
        if sys.platform == 'win32' and os.path.isdir(vendor):
            sys.path.insert(0, vendor)
        try:
            import pyodbc
        except ImportError:
            sys.exit('TAMBAS works on Windows only (pyodbc for Python 3.12, x64). '
                     'Do not install anything; tell the user.')
    host, port, database, win_auth, username, password = creds[:6]
    if win_auth:
        conn_str = ('DRIVER={%s};SERVER=%s,%s;DATABASE=%s;Trusted_Connection=yes;'
                    % (driver, host, port, database))
    else:
        conn_str = ('DRIVER={%s};SERVER=%s,%s;DATABASE=%s;UID=%s;PWD=%s'
                    % (driver, host, port, database, username, password))
    try:
        return pyodbc.connect(conn_str, timeout=timeout, readonly=True)
    except pyodbc.Error as exc:
        sys.exit(connection_failed(exc, driver, pyodbc.drivers, password))


def connection_failed(exc, driver, drivers, password=''):
    """The message when no connection could be made: what failed, and that the model stops there.
    Until 1.0.0 it listed the ODBC drivers after every error – Rhapsody 4.1 and Canto 4 then tried
    them one after the other against a server that was not there (beta 113, win-test: 5 failed calls)."""
    text = str(exc).replace(password, '***') if password else str(exc)
    stop = (' Tell the user in one sentence that TAMBAS could not be reached and why, and stop: no other '
            'driver, server, option or Python, no reading of the access data or of this script. The user '
            'checks the access data in Brain Agent: Skills -> TAMBAS -> Zugangsdaten.')
    if 'IM002' in text or 'Data source name not found' in text:
        try:
            available = ', '.join(drivers()) or '(none found)'
        except Exception:
            available = '(unknown)'
        return ('Connection failed: the ODBC driver "%s" of the access data is not installed '
                '(installed: %s).%s' % (driver, available, stop))
    return 'Connection failed: %s.%s' % (text.strip().rstrip('.'), stop)


def require_ident(value, label):
    if not IDENT.match(value):
        sys.exit('Invalid %s %r (letters, digits, _ $ # @ only).' % (label, value))
    return value


def openquery(linked, db2_sql):
    """Wrap DB2 for i SQL into an OPENQUERY call (single quotes doubled)."""
    return "SELECT * FROM OPENQUERY(%s, '%s')" % (linked, db2_sql.replace("'", "''"))


def cell(value, max_width):
    if value is None:
        return 'NULL'
    text = str(value).replace('\n', ' ').replace('\r', '')
    return text if len(text) <= max_width else text[:max_width - 1] + '…'


def print_rows(columns, rows, max_width=60):
    """Aligned table output; truncates very wide cells."""
    data = [[cell(v, max_width) for v in row] for row in rows]
    widths = [min(len(c), max_width) for c in columns]
    for row in data:
        for i, value in enumerate(row):
            widths[i] = max(widths[i], len(value))
    line = '-+-'.join('-' * w for w in widths)
    print(' | '.join(c[:widths[i]].ljust(widths[i]) for i, c in enumerate(columns)))
    print(line)
    for row in data:
        print(' | '.join(value.ljust(widths[i]) for i, value in enumerate(row)))
    print('\n(%d row%s)' % (len(rows), '' if len(rows) == 1 else 's'))


def write_csv(path, columns, rows):
    os.makedirs(os.path.dirname(os.path.abspath(path)) or '.', exist_ok=True)
    with open(path, 'w', newline='', encoding='utf-8-sig') as fh:
        writer = csv.writer(fh, delimiter=';')
        writer.writerow(columns)
        writer.writerows(rows)
    print('CSV: %s (%d rows)' % (os.path.abspath(path), len(rows)))


def write_json(path, columns, rows):
    os.makedirs(os.path.dirname(os.path.abspath(path)) or '.', exist_ok=True)
    data = [dict(zip(columns, row)) for row in rows]
    with open(path, 'w', encoding='utf-8') as fh:
        json.dump(data, fh, ensure_ascii=False, indent=2, default=str)
    print('JSON: %s (%d rows)' % (os.path.abspath(path), len(rows)))


def run_query(cursor, sql, args, params=None):
    cursor.execute(sql, params or [])
    first = True
    while True:
        if cursor.description is not None:
            columns = [d[0] for d in cursor.description]
            if args.max_rows and args.max_rows > 0:
                rows = cursor.fetchmany(args.max_rows)
                more = cursor.fetchone() is not None
            else:
                rows = cursor.fetchall()
                more = False
            if args.csv:
                write_csv(args.csv, columns, rows)
            elif args.json:
                write_json(args.json, columns, rows)
            else:
                if not first:
                    print()
                print_rows(columns, rows, max_width=args.width)
                if more:
                    print('NOTE: only the first %d rows are shown (--max-rows 0 shows all).'
                          % args.max_rows)
            if (args.csv or args.json) and more:
                print('NOTE: only the first %d rows are written (--max-rows 0 writes all).'
                      % args.max_rows)
            first = False
        elif first:
            print('OK (%d rows affected)' % cursor.rowcount)
            first = False
        try:
            if not cursor.nextset():
                break
        except Exception:
            break


def read_sql(value):
    if value == '-':
        return sys.stdin.read()
    if value.startswith('@'):
        with open(value[1:], encoding='utf-8') as fh:
            return fh.read()
    return value


def main():
    # German field texts from COLUMN_TEXT are UTF-8; keep them readable in the shell.
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding='utf-8', errors='replace')
        except (AttributeError, OSError):
            pass
    parser = argparse.ArgumentParser(
        description='Read-only TAMBAS / IBM i client (credentials from tambas.env).')
    parser.add_argument('--credentials', default=DEFAULT_CREDENTIALS,
                        help='Path to tambas.env (default: next to this script)')
    parser.add_argument('--linked', help='linked server (default: from the access data)')
    parser.add_argument('--driver', help='ODBC driver (default: from the access data)')
    parser.add_argument('--timeout', type=int, default=10)
    parser.add_argument('--max-rows', type=int, default=1000)
    parser.add_argument('--width', type=int, default=60)
    parser.add_argument('--csv', metavar='FILE')
    parser.add_argument('--json', metavar='FILE')
    sub = parser.add_subparsers(dest='command', required=True)

    p_libs = sub.add_parser('libs', help='List IBM i libraries (schemas)')
    p_libs.add_argument('--search', help='Filter name or text')

    p_tables = sub.add_parser('tables', help='List tables of a TAMBAS library')
    p_tables.add_argument('--schema', default=DEFAULT_SCHEMA)
    p_tables.add_argument('--search', help='Filter name or text')

    p_cols = sub.add_parser('columns', help='Show columns incl. German field text')
    p_cols.add_argument('table')
    p_cols.add_argument('--schema', default=DEFAULT_SCHEMA)
    p_cols.add_argument('--search', help='Filter column name or field text')

    p_head = sub.add_parser('head', help='First N rows of a table')
    p_head.add_argument('table')
    p_head.add_argument('n', nargs='?', type=int, default=20)
    p_head.add_argument('--schema', default=DEFAULT_SCHEMA)
    p_head.add_argument('--where', help='DB2 condition (without WHERE)')

    p_count = sub.add_parser('count', help='Count rows of a table')
    p_count.add_argument('table')
    p_count.add_argument('--schema', default=DEFAULT_SCHEMA)
    p_count.add_argument('--where', help='DB2 condition (without WHERE)')

    p_oq = sub.add_parser('oq', help='Run DB2 SQL through OPENQUERY (@file or - for stdin)')
    p_oq.add_argument('sql')

    p_query = sub.add_parser('query', help='Run SQL against the local SQL Server')
    p_query.add_argument('sql')

    # Allow the output options after the subcommand too (argparse would
    # otherwise reject "oq ... --csv out.csv").
    for p in (p_libs, p_tables, p_cols, p_head, p_count, p_oq, p_query):
        p.add_argument('--max-rows', type=int, default=argparse.SUPPRESS)
        p.add_argument('--width', type=int, default=argparse.SUPPRESS)
        p.add_argument('--csv', metavar='FILE', default=argparse.SUPPRESS)
        p.add_argument('--json', metavar='FILE', default=argparse.SUPPRESS)

    args = parser.parse_args()
    creds = load_credentials(args.credentials)
    print('# %s:%s/%s  auth=%s' % (creds[0], creds[1], creds[2], 'Windows' if creds[3] else 'SQL'))
    driver = args.driver or creds[7] or 'ODBC Driver 17 for SQL Server'
    conn = connect(creds, driver, args.timeout)
    cursor = conn.cursor()

    if not (args.linked or creds[6]):
        sys.exit(NO_ACCESS)
    linked = require_ident(args.linked or creds[6], 'linked server')
    schema = require_ident(args.schema, 'schema') if hasattr(args, 'schema') else None

    if args.command == 'libs':
        sql = ("SELECT SCHEMA_NAME, SCHEMA_TEXT FROM QSYS2.SYSSCHEMAS "
               "WHERE SCHEMA_NAME NOT LIKE 'Q%' AND SCHEMA_NAME NOT LIKE 'SYS%'")
        if args.search:
            sql += (" AND (UPPER(SCHEMA_NAME) LIKE '%s' OR UPPER(SCHEMA_TEXT) LIKE '%s')"
                    % (_like(args.search), _like(args.search)))
        sql += ' ORDER BY SCHEMA_NAME'
        run_query(cursor, openquery(linked, sql), args)

    elif args.command == 'tables':
        sql = ("SELECT TABLE_SCHEMA, TABLE_NAME, TABLE_TYPE, TABLE_TEXT "
               "FROM QSYS2.SYSTABLES WHERE TABLE_TYPE IN ('T', 'P', 'V') "
               "AND TABLE_SCHEMA = '%s'" % schema)
        if args.search:
            sql += (" AND (UPPER(TABLE_NAME) LIKE '%s' OR UPPER(TABLE_TEXT) LIKE '%s')"
                    % (_like(args.search), _like(args.search)))
        sql += ' ORDER BY TABLE_NAME'
        run_query(cursor, openquery(linked, sql), args)

    elif args.command == 'columns':
        table = require_ident(args.table, 'table')
        sql = ("SELECT COLUMN_NAME, DATA_TYPE, LENGTH, NUMERIC_SCALE, IS_NULLABLE, "
               "COLUMN_TEXT, COLUMN_HEADING FROM QSYS2.SYSCOLUMNS "
               "WHERE TABLE_SCHEMA = '%s' AND TABLE_NAME = '%s'" % (schema, table))
        if args.search:
            sql += (" AND (UPPER(COLUMN_NAME) LIKE '%s' OR UPPER(COLUMN_TEXT) LIKE '%s')"
                    % (_like(args.search), _like(args.search)))
        sql += ' ORDER BY ORDINAL_POSITION'
        run_query(cursor, openquery(linked, sql), args)

    elif args.command in ('head', 'count'):
        table = require_ident(args.table, 'table')
        where = (' WHERE ' + args.where) if args.where else ''
        if args.command == 'head':
            db2_sql = ('SELECT * FROM %s.%s%s FETCH FIRST %d ROWS ONLY'
                       % (schema, table, where, int(args.n)))
        else:
            db2_sql = 'SELECT COUNT(*) AS ROW_COUNT FROM %s.%s%s' % (schema, table, where)
        run_query(cursor, openquery(linked, db2_sql), args)

    elif args.command == 'oq':
        db2_sql = read_sql(args.sql).strip().rstrip(';').rstrip()
        run_query(cursor, openquery(linked, db2_sql), args)

    elif args.command == 'query':
        run_query(cursor, read_sql(args.sql), args)

    conn.close()


def _like(text):
    return '%%%s%%' % text.replace("'", "''").upper()


if __name__ == '__main__':
    main()
