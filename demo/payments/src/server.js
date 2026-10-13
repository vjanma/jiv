import http from "node:http";
import { Store } from "./store.js";
import { handleCharge } from "./handler.js";

const store = new Store();
const port = Number(process.env.PORT ?? 8787);

http
  .createServer(async (req, res) => {
    if (req.method !== "POST" || req.url !== "/charge") {
      res.writeHead(404).end();
      return;
    }
    let raw = "";
    for await (const chunk of req) raw += chunk;
    let body;
    try {
      body = JSON.parse(raw);
    } catch {
      res.writeHead(400, { "content-type": "application/json" }).end(JSON.stringify({ error: "invalid JSON" }));
      return;
    }
    const headers = { "idempotency-key": req.headers["idempotency-key"] };
    const out = await handleCharge(store, { headers, body });
    res.writeHead(out.status, { "content-type": "application/json" }).end(JSON.stringify(out.body));
  })
  .listen(port, () => console.log(`payments-demo listening on :${port}`));
