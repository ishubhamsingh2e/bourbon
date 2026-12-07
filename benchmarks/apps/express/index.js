const express = require("express");

const app = express();

const staticUser = {
  id: 1001,
  username: "alice_dev",
  email: "alice@example.com",
  role: "member",
  active: true,
};

app.get("/api/user", (_req, res) => {
  res.json(staticUser);
});

app.listen(8080, "0.0.0.0", () => {
  console.log("express listening on :8080");
});
