export const eyeColors = [
  ["Teal", 0.42, 1],
  ["Orange", 0.05, 0.95],
  ["Yellow", 0.11, 1],
  ["Lime", 0.21, 1],
  ["Sapphire", 0.57, 1],
  ["Purple", 0.83, 0.76],
  ["Green", 0.3, 1],
];

export const eyeCSS = (hue, sat) => `hsl(${Math.round(hue * 360)} ${Math.round(sat * 100)}% 50%)`;

export function settingsEye(settings) {
  const custom = settings.custom_eye_color;
  if (custom && custom.enabled) {
    return eyeCSS(custom.hue || 0, custom.saturation || 0);
  }
  const preset = eyeColors[settings.eye_color] || eyeColors[0];
  return eyeCSS(preset[1], preset[2]);
}

export const botEye = (bot) => bot?.eyes ? settingsEye(bot.eyes) : "";

export const volumes = [[0, "Mute"], [1, "Low"], [2, "Medium low"], [3, "Medium"], [4, "Medium high"], [5, "High"]];

export const locales = [["en-US", "English (US)"], ["en-GB", "English (GB)"], ["en-AU", "English (AU)"], ["de-DE", "German"], ["fr-FR", "French"], ["ja-JP", "Japanese"]];

export const languages = [
  ["en-US", "English (US)"], ["it-IT", "Italian"], ["es-ES", "Spanish"], ["fr-FR", "French"], ["de-DE", "German"],
  ["pt-BR", "Portuguese (BR)"], ["pl-PL", "Polish"], ["tr-TR", "Turkish"], ["ko-KR", "Korean"], ["zh-CN", "Chinese"],
  ["ru-RU", "Russian"], ["nt-NL", "Dutch"], ["uk-UA", "Ukrainian"], ["vi-VN", "Vietnamese"],
];

export const timezones = `Pacific/Honolulu America/Juneau America/Los_Angeles America/Phoenix America/Denver America/Lima
America/Chicago America/Bogota America/New_York America/Argentina/Buenos_Aires America/Santiago America/Sao_Paulo
America/Halifax America/St_Johns GMT Europe/Lisbon Europe/London Europe/Paris Europe/Athens Europe/Istanbul Europe/Moscow
Africa/Lagos Africa/Harare Africa/Addis_Ababa Asia/Dubai Asia/Tehran Asia/Karachi Asia/Kolkata Asia/Dhaka Asia/Bangkok
Asia/Jakarta Asia/Hong_Kong Asia/Singapore Asia/Manila Asia/Seoul Asia/Tokyo Australia/Perth Australia/Darwin
Australia/Adelaide Australia/Brisbane Australia/Sydney Pacific/Auckland`.split(/\s+/).map((z) => [z, z.replaceAll("_", " ")]);

export const actions = [
  ["Explore", "explore_start"],
  ["Go home", "intent_system_charger"],
  ["Sleep", "intent_system_sleep"],
  ["Fetch cube", "intent_imperative_fetchcube"],
  ["Listen for a beat", "intent_imperative_dance"],
];

export const intentGroups = [
  ["Greetings", [
    ["intent_greeting_hello", "Say hello"],
    ["intent_greeting_goodmorning", "Good morning"],
    ["intent_greeting_goodnight", "Good night"],
    ["intent_greeting_goodbye", "Goodbye"],
    ["intent_seasonal_happynewyear", "Happy new year"],
    ["intent_seasonal_happyholidays", "Happy holidays"],
  ]],
  ["Reactions", [
    ["intent_imperative_affirmative", "React to yes"],
    ["intent_imperative_negative", "React to no"],
    ["intent_imperative_praise", "React to praise"],
    ["intent_imperative_abuse", "React to being scolded"],
    ["intent_imperative_love", "React to love"],
    ["intent_imperative_apologize", "React to an apology"],
  ]],
  ["Movement", [
    ["intent_explore_start", "Explore"],
    ["intent_system_charger", "Go to the charger"],
    ["intent_system_sleep", "Go to sleep"],
    ["intent_imperative_come", "Come here"],
    ["intent_imperative_lookatme", "Look at me"],
    ["intent_imperative_forward", "Go forward"],
    ["intent_imperative_backup", "Back up"],
    ["intent_imperative_turnleft", "Turn left"],
    ["intent_imperative_turnright", "Turn right"],
    ["intent_imperative_turnaround", "Turn around"],
  ]],
  ["Games and tricks", [
    ["intent_play_specific_extend", "Play a game or trick"],
    ["intent_play_anytrick", "Do any trick"],
    ["intent_imperative_dance", "Listen for a beat"],
    ["intent_imperative_fetchcube", "Fetch the cube"],
    ["intent_imperative_findcube", "Find the cube"],
    ["intent_play_rollcube", "Roll the cube"],
    ["intent_play_popawheelie", "Pop a wheelie"],
    ["intent_play_pickupcube", "Pick up the cube"],
    ["intent_play_fistbump", "Fist bump"],
    ["intent_play_keepaway", "Keep away"],
    ["intent_play_blackjack", "Blackjack"],
    ["intent_blackjack_hit", "Blackjack: hit"],
    ["intent_blackjack_stand", "Blackjack: stand"],
  ]],
  ["Clock, weather and questions", [
    ["intent_clock_time", "Show the time"],
    ["intent_clock_settimer_extend", "Set a timer"],
    ["intent_clock_checktimer", "Check the timer"],
    ["intent_global_stop_extend", "Stop the timer"],
    ["intent_weather_extend", "Show the weather"],
    ["intent_knowledge_promptquestion", "Listen for a question"],
    ["intent_character_age", "Show his age"],
  ]],
  ["Sound and eyes", [
    ["intent_imperative_volumelevel_extend", "Set the volume"],
    ["intent_imperative_volumeup", "Volume up"],
    ["intent_imperative_volumedown", "Volume down"],
    ["intent_imperative_quiet", "Be quiet"],
    ["intent_imperative_shutup", "Shut up"],
    ["intent_imperative_eyecolor_specific_extend", "Set the eye color"],
    ["intent_imperative_eyecolor", "Change the eye color"],
  ]],
  ["People and photos", [
    ["intent_names_ask", "Say who I am"],
    ["intent_names_username_extend", "Learn a name"],
    ["intent_photo_take_extend", "Take a photo"],
    ["intent_message_recordmessage_extend", "Record a message"],
    ["intent_message_playmessage_extend", "Play a message"],
    ["intent_amazon_signin", "Sign in to Alexa"],
  ]],
];

export const intentParams = {
  intent_imperative_volumelevel_extend: ["volume_level", "Volume", [["VOLUME_1", "Low"], ["VOLUME_2", "Medium low"], ["VOLUME_3", "Medium"], ["VOLUME_4", "Medium high"], ["VOLUME_5", "High"]]],
  intent_imperative_eyecolor_specific_extend: ["eye_color", "Color", ["TEAL", "ORANGE", "YELLOW", "GREEN", "BLUE", "PURPLE"].map((c) => ["COLOR_" + c, c[0] + c.slice(1).toLowerCase()])],
  intent_play_specific_extend: ["entity_behavior", "Game", [["blackjack", "Blackjack"], ["fist_bump", "Fist bump"], ["roll_cube", "Roll the cube"], ["pop_a_wheelie", "Pop a wheelie"], ["pick_up_cube", "Pick up the cube"], ["keep_away", "Keep away"]]],
  intent_photo_take_extend: ["entity_photo_selfie", "Photo of", [["", "Whatever he sees"], ["photo_selfie", "Me"]]],
  intent_global_stop_extend: ["what_to_stop", "Stop", [["timer", "The timer"]]],
  intent_clock_settimer_extend: ["timer_duration", "Seconds", "number"],
  intent_names_username_extend: ["username", "Name", "text"],
  intent_message_recordmessage_extend: ["given_name", "For", "text"],
  intent_message_playmessage_extend: ["given_name", "For", "text"],
};

export const commandArgs = [["!botSerial", "Robot's ESN"], ["!speechText", "What was said"], ["!intentName", "Command name"], ["!locale", "Language"]];

export const luaSnippets = [
  ["Behavior", [
    ["assumeBehaviorControl(20)\n", "Take control"],
    ["releaseBehaviorControl()\n", "Release control"],
  ]],
  ["Robot", [
    ["sayText(\"hello!\")\n", "Say something"],
    ["playAnimation(\"anim_onboarding_reacttoface_happy_01\")\n", "Play an animation"],
    ["moveWheels(100, 100, 100, 100)\n", "Move the wheels"],
    ["moveLift(2)\n", "Move the lift"],
    ["moveHead(2)\n", "Move the head"],
    ["showImage(\"/path/to/image.png\", 3000)\n", "Show an image"],
  ]],
  ["Other", [
    ["sleep(1000)\n", "Wait a second"],
    ["getHTTPRequest(\"http://192.168.1.10/\", 5)\n", "Send a GET request"],
    ["postHTTPRequest(\"http://192.168.1.10/\", \"application/json\", \"{}\", 5)\n", "Send a POST request"],
  ]],
];
