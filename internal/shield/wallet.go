package shield

import _ "embed"

//go:embed risk.js
var Risk []byte

//go:embed watch.js
var watch string

//go:embed popup.js
var popup []byte

const walletVersion = "1.5.0"

func walletFiles() map[string][]byte {
	return map[string][]byte{
		"manifest.json": []byte(`{"manifest_version":3,"minimum_chrome_version":"102","name":"Pulse Guard · Подписи","version":"` + walletVersion + `","description":"Предупреждения перед запросами EVM на выбранной вкладке.","permissions":["activeTab","scripting"],"action":{"default_popup":"popup.html","default_title":"Pulse Guard · Проверить запросы"}}`),
		"popup.html":    []byte(`<!doctype html><html lang="ru"><meta charset="utf-8"><style>body{width:290px;padding:12px;background:#13182e;color:#eef6ff;font:14px/1.5 system-ui}button{border:none;border-radius:10px;padding:10px 14px;background:#7ff2dc;color:#10243a;font:inherit;cursor:pointer}strong{font-size:18px}</style><strong>Pulse Guard · Подписи</strong><p>Показывать предупреждение перед прямыми запросами к window.ethereum.request на этой странице до её перезагрузки.</p><button>Включить на этой вкладке</button><p id="status" role="status">Страница может обойти или имитировать предупреждение. Другие кошельки и ранее сохранённые методы могут остаться вне проверки.</p><script src="popup.js"></script></html>`),
		"popup.js":      popup,
		"watch.js":      []byte("(()=>{\n'use strict'\n" + string(Risk) + "\n" + watch + "\n})()"),
	}
}
