/// <reference path="../pb_data/types.d.ts" />

// Covers every way a project is created: cote add, the first event, and the collection API.
onRecordCreate((e) => {
  e.next();
  require(`${__hooks}/lib/portfolio.js`).attachProject(e.app, e.record);
}, "projects");
