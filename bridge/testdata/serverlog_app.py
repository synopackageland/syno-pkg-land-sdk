"""An App that fails and writes detail lines, for serverlog_test.go."""
from synopkgland_app import App, serverlog

details = serverlog.declare({"id": "db"})
db = details.category("db")
details.open()

app = App()


@app.method("log.crash")
def crash(ctx, params):
    raise RuntimeError("secret text")


@app.method("log.logged")
def logged(ctx, params):
    e = serverlog.cause(RuntimeError("secret text"), "db.locked")
    serverlog.failed("log.logged", "internal", e)
    raise e


@app.method("log.detail")
def detail(ctx, params):
    if db.on:
        db.line("query", rows=3)
    return {"on": db.on, "ref": serverlog.ref_of()}


app.run()
