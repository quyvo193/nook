---
type: added
---
Chat write access for API tokens and MCP: `chat:write` posts in channels as a bot with the name of the token

- The MCP tool `post_message` and `POST /chat/conversations/{conversation_id}/messages` of the public API post into a channel that the token's creator is in, or reply in a thread. The message never shows as written by the creator, and direct messages are refused
