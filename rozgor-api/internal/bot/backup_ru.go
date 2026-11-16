package bot

// ruBackupMessages holds the Russian texts of the keys in backup.go (see catalog_ru_test.go).
var ruBackupMessages = map[string]string{
	msgDBBackupCaption: "🗄 <b>Зашифрованная резервная копия базы</b> · %s\n\n" + // HTML
		"Внутри — данные всех семей. Как открыть и восстановить — DEPLOY.md, раздел «Zaxira nusxa». " +
		"Не храните пароль вместе с файлом.",
	msgDBBackupFailTooLarge: "⚠️ Ночная резервная копия не отправлена: зашифрованный файл больше лимита Telegram (50 МБ). " +
		"Нужно пересмотреть способ резервного копирования; подробности — в логе приложения.",
	msgDBBackupFailDatabase: "⚠️ Ночная резервная копия не отправлена: ошибка чтения из базы. " +
		"Приложение попробует ещё раз; подробности — в логе приложения.",
	msgDBBackupFailOther: "⚠️ Ночная резервная копия не отправлена. " +
		"Приложение попробует ещё раз; подробности — в логе приложения.",
}
