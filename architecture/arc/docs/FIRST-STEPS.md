# First steps with Systems42 and an AI harness

*Draft*

Claude Code and Codex are AI harnesses. They let you chat with an AI that can
read and edit files in your project folder. In this guide, you’ll use either
desktop app to ask a question about a wiki and turn a note into a requirement.

## Get the Systems42 wiki on your computer

If you already have a Systems42 project wiki or a clone of `meta`, use that
folder. Otherwise, you can clone `meta` with GitHub Desktop. Cloning makes a
local copy of the repository.
[Download GitHub Desktop](https://desktop.github.com/)

1. In GitHub Desktop, choose **File → Clone Repository…**, then select **URL**.
2. Paste `https://github.com/systems42-org/meta` into the URL field, choose
   where to save the folder, and click **Clone**.
   [Systems42 repository](https://github.com/systems42-org/meta)

In the next section, select your wiki folder. It contains `AGENTS.md` and the
`raw/` and `wiki/` folders.

### To be Done

Update this section once the Starter Kit is available. Link to the ZIP, explain
how to extract it, and show which folder to open in Claude Code or Codex.

## Open the wiki in your app

### Claude Code

1. Install the Claude desktop app and sign in with an account that has access to
   Claude Code. [Download Claude](https://claude.com/download)
2. Click **Code** in the sidebar. In the environment menu next to the message
   box, select the first entry under **Local**.
3. In the folder menu next to it, click **Open folder…** and select the wiki folder.
   Claude Code loads the wiki instructions through the `CLAUDE.md` file in
   that folder. [Claude Code desktop guide](https://code.claude.com/docs/en/desktop-quickstart)
4. Choose **Plan** below the message box for the first, read-only exercise.
   [Claude Code permission modes](https://code.claude.com/docs/en/desktop#choose-a-permission-mode)

### Codex

1. Install the ChatGPT desktop app, sign in, and select **Codex** from the
   **ChatGPT** dropdown. [ChatGPT desktop quickstart](https://learn.chatgpt.com/docs/quickstart#setup)
2. Press **⌘O** on macOS or **Ctrl+O** on Windows or Linux to open a folder.
   Select the wiki folder. Codex loads the wiki instructions from `AGENTS.md` there.
   [Codex desktop shortcuts](https://learn.chatgpt.com/docs/app/commands)
3. Open that project and start a **New chat** from it. If you see a **Work in**
   menu, select **Local** to work with the files on your computer.

## Ask your first question

Paste this message into either app and press Enter.

> How do I add a new requirement to this project? Read the project instructions and explain the steps in plain English.

The reply should tell you to save your note in `raw/` and explain what to say to
start Capture. If your wiki is empty, it should guide you through the one-time
setup first. [Capture workflow](../_system/workflows/capture.md) · [Bootstrap workflow](../_system/workflows/bootstrap.md)

## Capture your requirement

Capture turns a source note into wiki pages you can review.

### Example with a room booking system

To try this example, open a fresh project wiki in Claude Code or Codex. If
you’re working from `meta`, you can create one with the Starter Guide.
[Create a project wiki](GETTING-STARTED.md#starting-another-project-or-starting-over)

1. In Claude Code, choose **Manual** so Claude can ask before applying changes.
   In Codex, use the default local project permissions, which allow file edits.
   If the wiki is empty, send this message to set it up.

   > Run the bootstrap workflow for a practice project called Room Booking. The vision is to help office coordinators find and reserve meeting rooms. Start with the term “reservation” and the stakeholder “office coordinator.”

2. Open a text editor such as Notepad or TextEdit in plain text mode. Paste the
   note below and save it as `prevent-double-booking.md` directly inside `raw/`
   in your project folder.

   ```text
   # Prevent double booking

   When an office coordinator requests a meeting room, the booking system must
   reject the request if the requested time overlaps an existing reservation
   for the same room. Tell the coordinator that the room is already booked.
   ```

3. Send this message in either app.

   > Capture the new requirement in `raw/prevent-double-booking.md` using the Systems42 Capture workflow.

4. Answer the app’s questions about the requirement. It might ask whether a
   booking can start at the exact time another booking ends. You could answer,
   “Yes. If a booking ends at 10:00, the next one can start at 10:00.”
5. Open the requirement page the app links to when it finishes. Check that it
   reflects your answer and that it links back to the source note. You can find
   the original note in `raw/ingested/` after capture.
   [Capture workflow](../_system/workflows/capture.md)

### Now capture your own requirement

Open your project wiki and save your own note in `raw/`. Send the same Capture
message, replacing `raw/prevent-double-booking.md` with the path to your note.
