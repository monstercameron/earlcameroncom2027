// The cards a reply can show: questions, a plan, a quiz, flashcards, a
// recipe, a translation and the weather, and study mode.
import { ok, open, click, find, has, text, ask, idle, turns, axe, fits, finish, until, wait, phone, type, send } from "./lib.mjs";

const p = await open();
const shot = async n => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/card-${n}-${phone ? "phone" : "wide"}.png` }).catch(() => {}); };
const card = () => text(p, '[data-ec="card"]');
const last = async () => (await turns(p)).at(-1);
const mine = () => p.evaluate(() => [...document.querySelectorAll('[data-ec="turn"]')].at(-2)?.innerText || "");
const show = (name, v, after = "say done") => ask(p, `call ${name} ${JSON.stringify(v)}\n${after}`);
const pressed = n => p.evaluate(n => [...document.querySelectorAll('[data-ec="card"] button')].filter(b => b.innerText.startsWith(n)).at(-1)?.ariaPressed, n);
const look = async n => { await axe(p, n); await fits(p, n); await shot(n.replace(/\W+/g, "-")); };
// answering sends a message, whose reply is another
const answered = async f => { const n = await p.evaluate(() => Math.max(0, ...[...document.querySelectorAll('article[aria-setsize]')].map(x => +x.ariaSetSize))); await f(); await until(p, n => Math.max(0, ...[...document.querySelectorAll('article[aria-setsize]')].map(x => +x.ariaSetSize)) >= n + 2, n); await idle(p); await wait(300); };

// --- questions
await show("ask_reader", { questions: [{ ask: "Tea or coffee?", kind: "one", options: ["Tea", "Coffee"] }] });
ok("a question with answers to tap", /Tea or coffee/.test(await card()), await card()); await look("a question");
await answered(() => click(p, "Coffee", '[data-ec="card"]'));
ok("one tap answers it", /Coffee/.test(await mine()), await mine());
ok("and it can't be answered twice", !await has(p, "Skip", '[data-ec="card"]') && /Tea, Coffee/.test(await card()), await card());

await show("ask_reader", { questions: [{ ask: "Which days?", kind: "many", options: ["Monday", "Tuesday", "Friday"] }, { ask: "What matters most?", kind: "rank", options: ["Price", "Speed", "Looks"] }, { ask: "Where?", kind: "one", options: ["Here", "There"] }] });
await click(p, "Monday", '[data-ec="card"]'); await click(p, "Friday", '[data-ec="card"]'); await click(p, "Tuesday", '[data-ec="card"]'); await click(p, "Tuesday", '[data-ec="card"]');
ok("several can be picked", await pressed("Monday") === "true" && await pressed("Tuesday") === "false" && await pressed("Friday") === "true");
await click(p, "Move Looks up", '[data-ec="card"]'); await click(p, "Move Looks up", '[data-ec="card"]');
ok("and put in order", /1\s*Looks[\s\S]*2\s*Price[\s\S]*3\s*Speed/.test(await card()), await card());
await p.evaluate(() => [...document.querySelectorAll('[data-ec="card"] textarea[name="other-2"]')].at(-1).focus()); await p.keyboard.type("On the roof");
await look("three questions");
await answered(() => click(p, "Send answers", '[data-ec="card"]'));
const said = await mine();
ok("the answers are sent together", /Which days\? Monday, Friday/.test(said) && /1\. Looks, 2\. Price, 3\. Speed/.test(said) && /Where\? On the roof/.test(said), said);

const own = async (n, s) => { await p.evaluate(n => [...document.querySelectorAll(`[data-ec="card"] textarea[name="other-${n}"]`)].at(-1).focus(), n); await p.keyboard.type(s); };
await show("ask_reader", { questions: [{ ask: "Tea or coffee?", kind: "one", options: ["Tea", "Coffee"] }] });
await own(0, "but decaf"); await click(p, "Coffee", '[data-ec="card"]'); await wait(500);
ok("an answer can have detail added", await has(p, "Send answers", '[data-ec="card"]') && await pressed("Coffee") === "true");
await answered(() => click(p, "Send answers", '[data-ec="card"]')); ok("and is sent with it", /Coffee, but decaf/.test(await mine()), await mine());
await show("ask_reader", { questions: [{ ask: "What should the page say?", kind: "text" }] }); await own(0, "Welcome to the harbour");
await p.keyboard.down("Shift"); await p.keyboard.press("Enter"); await p.keyboard.up("Shift"); await p.keyboard.type("Mind the step"); await look("an open question");
await answered(() => p.keyboard.press("Enter")); ok("an open question is answered in my own words", /Welcome to the harbour\s+Mind the step/.test(await mine()) && !/What should/.test(await mine()), await mine());

// --- a plan
await show("propose_plan", { title: "Boats of the harbour", steps: ["List the boats", "Compare them", "Write it up"] });
await look("a plan");
await click(p, "Change the steps", '[data-ec="card"]');
await p.evaluate(() => { const t = document.querySelector('[data-ec="card"] textarea'); t.focus(); t.setSelectionRange(t.value.length, t.value.length); }); await p.keyboard.type("\nCheck the prices");
await answered(() => click(p, "Start with these", '[data-ec="card"]'));
ok("a changed plan is sent", /4\. Check the prices/.test(await mine()), await mine());
ok("a used plan can't be started", !await has(p, "Start research", '[data-ec="card"]'));
await show("propose_plan", { title: "Boats", steps: ["Look", "Write"] });
await answered(() => click(p, "Start research", '[data-ec="card"]')); ok("a plan is started", /Start the research/.test(await mine()), await mine());

// --- a quiz
const quiz = { title: "Capitals", questions: [{ ask: "Capital of France?", options: ["Lyon", "Paris", "Nice"], answer: "Paris", why: "It has been for centuries.", hint: "It has a tower." }, { ask: "Capital of Peru?", options: ["Lima", "Cusco"], answer: "Lima", why: "Cusco was the Inca one." }] };
await show("make_quiz", quiz);
await click(p, "Give me a hint", '[data-ec="card"]'); ok("a hint", /It has a tower/.test(await card()));
await look("a quiz");
await click(p, "Lyon", '[data-ec="card"]');
ok("a wrong answer is marked, and explained", /Not quite\.\s+It has been/.test(await card()) && /Paris Right answer/.test(await card()) && /Lyon Your answer/.test(await card()), await card());
await look("a quiz answered");
await click(p, "Next", '[data-ec="card"]'); await click(p, "Lima", '[data-ec="card"]'); ok("a right one", /Right\.\s+Cusco/.test(await card()), await card());
await click(p, "See how you did", '[data-ec="card"]'); ok("the score", /You got 1 of 2 right/.test(await card()), await card()); await look("a score");
await click(p, "Try those again", '[data-ec="card"]'); ok("only the missed ones again", /Question 1 of 1/.test(await card()) && /France/.test(await card()), await card());
await click(p, "Paris", '[data-ec="card"]'); await click(p, "See how you did", '[data-ec="card"]'); await click(p, "Start again", '[data-ec="card"]'); ok("the whole quiz again", /Question 1 of 2/.test(await card()));
await click(p, "Nice", '[data-ec="card"]'); await click(p, "Next", '[data-ec="card"]'); await click(p, "Cusco", '[data-ec="card"]'); await click(p, "See how you did", '[data-ec="card"]');
await answered(() => click(p, "Go over the ones I missed", '[data-ec="card"]')); ok("going over what was wrong", /Capital of Peru\? I said: Cusco/.test(await mine()), await mine());

// --- flashcards
await show("make_flashcards", { title: "Spanish words", cards: [{ front: "gato", back: "cat" }, { front: "perro", back: "dog" }, { front: "casa", back: "house" }] });
const flash = () => p.evaluate(() => [...document.querySelectorAll('[data-ec="card"] button')].find(b => /Turn it/.test(b.innerText))?.innerText || "");
ok("a flashcard", /gato/.test(await flash()), await flash()); await look("flashcards");
await p.evaluate(() => [...document.querySelectorAll('[data-ec="card"] button')].find(b => /Turn it/.test(b.innerText)).click()); ok("turns over", await until(p, () => [...document.querySelectorAll('[data-ec="card"] button')].some(b => /cat[\s\S]*Turn it back/.test(b.innerText))));
await click(p, "Again", '[data-ec="card"]'); ok("the next one", /perro/.test(await flash()), await flash());
await click(p, "I know it", '[data-ec="card"]'); await click(p, "I know it", '[data-ec="card"]'); ok("an unknown one comes back", /gato/.test(await flash()) && /2 known, 1 to go/.test(await card()), await card());
await click(p, "I know it", '[data-ec="card"]'); ok("until all are known", /You know all 3 cards/.test(await card()), await card());
await click(p, "Go through them again", '[data-ec="card"]'); await click(p, "Shuffle", '[data-ec="card"]'); ok("and again", /0 known, 3 to go/.test(await card()));

// --- a recipe
await show("show_recipe", { title: "Pancakes", serves: 2, time: "20 minutes", ingredients: [{ amount: 1.5, unit: "cups", name: "flour" }, { amount: 100, unit: "ml", name: "milk" }, { name: "salt" }], steps: [{ text: "Whisk it all." }, { text: "Fry until golden.", minutes: 0.05 }, { text: "Rest.", minutes: 5 }] });
ok("a recipe", /1½ cups flour/.test(await card()) && /100 ml milk/.test(await card()), await card()); await look("a recipe");
await click(p, "More servings", '[data-ec="card"]'); await click(p, "More servings", '[data-ec="card"]'); ok("for more people", /Serves 4/.test(await card()) && /3 cups flour/.test(await card()) && /200 ml milk/.test(await card()), await card());
await click(p, "Time 5:00", '[data-ec="card"]'); await wait(1500); ok("a timer runs", /4:5\d/.test(await card()), await card());
await click(p, "Another minute", '[data-ec="card"]'); ok("for longer", /5:5\d/.test(await card()), await card());
await click(p, "Time 0:03", '[data-ec="card"]'); ok("and rings", await until(p, () => /Time's up/.test([...document.querySelectorAll('[data-ec="card"]')].at(-1).innerText)));
await shot("a-recipe-timed"); for (let i = 0; i < 2; i++) await click(p, "Stop", '[data-ec="card"]');
ok("a timer stops", await has(p, "Time 5:00", '[data-ec="card"]'));

// --- a translation
await show("show_translation", { text: "Where is the harbour?", result: "¿Dónde está el puerto?", from: "English", to: "Spanish", lang: "es", say: "DON-deh es-TAH el PWEHR-toh", note: "Use usted with strangers.", others: ["¿Por dónde queda el puerto?"] });
ok("a translation", /¿Dónde está el puerto\?/.test(await card()) && await p.evaluate(() => !!document.querySelector('[data-ec="card"] [lang="es"]')), await card()); await look("a translation");

// --- the state of a card outlives it, and a call with the same ID doesn't get it
await show("make_quiz", { ...quiz, title: "Again" }); ok("a new quiz starts afresh", /Question 1 of 2/.test(await card()) && !/Right answer/.test(await p.evaluate(() => [...document.querySelectorAll('[data-ec="card"]')].at(-1).innerText)), await card());

// --- study mode
await click(p, "Options", '[data-ec="composer"]'); await click(p, "Study mode"); await wait(300); await p.keyboard.press("Escape"); await wait(200);
await ask(p, "echo"); ok("study mode changes the instructions", /study|tutor|teach/i.test(await last()) || /study|tutor/i.test(await text(p, '[data-ec="turn"]')), (await text(p, '[data-ec="composer"]')));
await shot("study");
await finish();
