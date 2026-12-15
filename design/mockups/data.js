// Sample library for the mockups. Every prompt, author and vote count here is made up.
window.CATS = [
  { id: 'refactor', name: 'Refactor' },
  { id: 'debug', name: 'Debug' },
  { id: 'test', name: 'Test' },
  { id: 'review', name: 'Review' },
  { id: 'write', name: 'Write' },
  { id: 'plan', name: 'Plan' },
  { id: 'explore', name: 'Explore' },
  { id: 'ship', name: 'Ship' },
];

window.PROMPTS = [
  {
    slug: 'be-delusional', title: 'Be delusional', cat: 'plan', by: 'DannyMac180', votes: 431,
    blurb: 'Push a task by an order of magnitude, locked to an invariant and a proof bar.',
    src: 'https://github.com/DannyMac180/skills/blob/main/be-delusional/SKILL.md', srcLabel: 'github.com/DannyMac180/skills', read: '11 Dec 2026',
    file: 'samples/be-delusional.md',
  },
  {
    slug: 'delete-half', title: 'Delete half the code', cat: 'refactor', by: 'marlow', votes: 412,
    blurb: 'Finds what can go before adding anything.',
    intro: 'Before you add a single line, read this module and list everything that could be removed without changing what it does.',
    steps: [
      'List every function, flag and config key that no test or caller reaches.',
      'For each one, say what breaks if it goes. If nothing breaks, delete it.',
      'Run the tests after each deletion, not at the end.',
      'Stop when the next deletion needs a decision from me, and ask it in one line.',
    ],
    outro: 'Report the line count before and after, and anything you kept only because you were unsure.',
  },
  {
    slug: 'duck-argues', title: 'The rubber duck that argues back', cat: 'debug', by: 'quill', votes: 388,
    blurb: 'Makes the agent attack your theory before fixing anything.',
    intro: 'I am going to tell you what I think the bug is. Do not agree with me.',
    steps: [
      'Restate my theory in one sentence.',
      'Give the two strongest reasons it is wrong.',
      'Name the cheapest experiment that would tell my theory from yours.',
      'Run it and show me the output before you change any code.',
    ],
    outro: 'Only fix the bug once the experiment has picked a side.',
  },
  {
    slug: 'failing-first', title: 'Write the failing test first', cat: 'test', by: 'tessera', votes: 301,
    blurb: 'No fix lands until a test has failed for the right reason.',
    intro: 'Do not touch the code under test yet. First make the problem visible.',
    steps: [
      'Write one test that fails because of this bug and nothing else.',
      'Show me the failure message and explain why it is the right failure.',
      'Make the smallest change that turns it green.',
      'Run the whole suite and list anything else that moved.',
    ],
    outro: 'If you cannot write the failing test, tell me why instead of guessing at a fix.',
  },
  {
    slug: 'three-am', title: 'Explain it to the on-call at 3am', cat: 'write', by: 'pell', votes: 276,
    blurb: 'Turns a wall of docs into what a tired person needs.',
    intro: 'Rewrite this runbook for someone who was asleep four minutes ago and has never seen this service.',
    steps: [
      'Open with what is broken and the one command that checks it.',
      'Give each fix as numbered steps with the exact command to paste.',
      'Say what "worked" looks like after every step.',
      'Put the background and the history at the very end.',
    ],
    outro: 'Cut any sentence that does not change what the reader does next.',
  },
  {
    slug: 'embarrassing-bug', title: 'Find the bug I would be embarrassed by', cat: 'review', by: 'ondine', votes: 254,
    blurb: 'A review that hunts for the one mistake that matters.',
    intro: 'Review this change as if you will be the one explaining the outage.',
    steps: [
      'Ignore style. Look only for inputs that produce a wrong result or a crash.',
      'For each suspect, write the exact input and the wrong output.',
      'Try it. Keep only the ones you could make happen.',
      'Rank what is left by how bad the morning after would be.',
    ],
    outro: 'If you find nothing real, say so plainly. Do not pad the list.',
  },
  {
    slug: 'librarian-names', title: 'Name things like a librarian', cat: 'refactor', by: 'vesper', votes: 197,
    blurb: 'Renames until a stranger could find everything.',
    intro: 'Read the names in this package as someone who has never seen the code.',
    steps: [
      'List every name that needs its definition read before it makes sense.',
      'Propose a replacement that says what the thing holds or does.',
      'Use one word for one idea across the whole package.',
      'Apply the renames in a single change with no behavior edits.',
    ],
    outro: 'Leave a short table of old name to new name in the summary.',
  },
  {
    slug: 'five-whys-flaky', title: 'Five whys for a flaky test', cat: 'debug', by: 'marlow', votes: 163,
    blurb: 'Chases a flake to its cause instead of adding a retry.',
    intro: 'This test fails about one run in twenty. A retry is not an answer.',
    steps: [
      'Run it until it fails and keep the full output of the failing run.',
      'Ask why it failed, then why that happened, five times over.',
      'At each step, show the evidence, not a guess.',
      'Fix the deepest cause you could prove.',
    ],
    outro: 'Then run it two hundred times and tell me the count of failures.',
  },
  {
    slug: 'three-plans', title: 'Plan it three ways, build one', cat: 'plan', by: 'ilex', votes: 148,
    blurb: 'Forces real alternatives before any code is written.',
    intro: 'Before building, give me three plans that differ in kind, not in detail.',
    steps: [
      'One plan that changes the least.',
      'One plan that deletes the thing causing the problem.',
      'One plan you would pick with twice the time.',
      'For each, name the first thing that could prove it wrong.',
    ],
    outro: 'Recommend one, say what you are giving up, then wait for my go-ahead.',
  },
  {
    slug: 'customer-notes', title: 'Ship notes a customer would read', cat: 'ship', by: 'quill', votes: 121,
    blurb: 'Release notes in the reader\'s words, not the commit log\'s.',
    intro: 'Turn this list of merged changes into notes for the people who use the product.',
    steps: [
      'Group changes by what the customer can now do, not by team or ticket.',
      'Lead with the change most people will notice.',
      'Write each line as something they can try today.',
      'Move internal changes to one closing line or drop them.',
    ],
    outro: 'Keep it under 150 words.',
  },
  {
    slug: 'tourist-map', title: 'Map the codebase like a tourist', cat: 'explore', by: 'tessera', votes: 109,
    blurb: 'A first-day map of a repo you have never opened.',
    intro: 'You have one hour in this repository and no guide. Draw me the map.',
    steps: [
      'Find where a request comes in and follow one all the way to the database.',
      'Name the five files someone must read first, in order.',
      'Mark the places that look dangerous to change, and say why.',
      'List three questions the code could not answer.',
    ],
    outro: 'Draw the map as a short outline, not an essay.',
  },
];

// Skills found in the skills folder on this machine that are not in the public library. Invented.
window.LOCAL = [
  {
    slug: 'standup-from-git', title: 'Standup notes from git', local: true,
    blurb: 'Turn yesterday\'s commits into three lines for standup.',
    intro: 'Read my commits since the last working day and write my standup.',
    steps: ['List what shipped, one line each, in plain words.', 'List what is in progress and what it is waiting on.', 'Name one thing that is blocked, or say nothing is.'],
    outro: 'Three lines at most. No commit hashes.',
  },
  {
    slug: 'rename-pass', title: 'One rename pass before review', local: true,
    blurb: 'Rename unclear names in the diff before anyone reads it.',
    intro: 'Before I ask for review, read only the lines this branch changed.',
    steps: ['List every new name that needs its comment to be understood.', 'Propose one better name for each, and say what it replaces.', 'Apply the renames I accept and nothing else.'],
    outro: 'Do not touch names outside the diff.',
  },
];
