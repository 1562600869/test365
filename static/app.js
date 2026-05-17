const API_BASE = '/api';

const state = {
    currentConversationId: null,
    conversations: [],
    documents: [],
    currentContext: [],
    isSending: false
};

const elements = {
    chatContainer: document.getElementById('chat-container'),
    chatInput: document.getElementById('chat-input'),
    sendBtn: document.getElementById('send-btn'),
    fileInput: document.getElementById('file-input'),
    conversationList: document.getElementById('conversation-list'),
    documentList: document.getElementById('document-list'),
    currentTitle: document.getElementById('current-title'),
    newChatBtn: document.getElementById('new-chat-btn'),
    refreshStatsBtn: document.getElementById('refresh-stats'),
    contextPanel: document.getElementById('context-panel'),
    contextList: document.getElementById('context-list'),
    closeContextBtn: document.getElementById('close-context'),
    toast: document.getElementById('toast')
};

function showToast(message, type = 'info') {
    elements.toast.textContent = message;
    elements.toast.className = `toast show ${type}`;
    setTimeout(() => {
        elements.toast.className = 'toast';
    }, 3000);
}

async function fetchAPI(endpoint, options = {}) {
    const response = await fetch(`${API_BASE}${endpoint}`, {
        headers: {
            'Content-Type': 'application/json',
            ...options.headers
        },
        ...options
    });
    
    if (!response.ok) {
        const error = await response.json().catch(() => ({ error: '请求失败' }));
        throw new Error(error.error || `HTTP ${response.status}`);
    }
    
    return response.json();
}

async function loadStats() {
    try {
        const stats = await fetchAPI('/stats');
        document.getElementById('stat-docs').textContent = stats.documents;
        document.getElementById('stat-paragraphs').textContent = stats.paragraphs;
        document.getElementById('stat-words').textContent = stats.total_words;
        document.getElementById('stat-vocab').textContent = stats.vocab_size;
    } catch (error) {
        console.error('Failed to load stats:', error);
    }
}

async function loadConversations() {
    try {
        state.conversations = await fetchAPI('/conversations');
        renderConversations();
    } catch (error) {
        console.error('Failed to load conversations:', error);
    }
}

function renderConversations() {
    if (state.conversations.length === 0) {
        elements.conversationList.innerHTML = '<div class="empty-state">暂无对话</div>';
        return;
    }

    elements.conversationList.innerHTML = state.conversations.map(conv => `
        <div class="conversation-item ${conv.id === state.currentConversationId ? 'active' : ''}" 
             data-id="${conv.id}">
            <span class="conversation-item-title" title="${conv.title}">${escapeHtml(conv.title)}</span>
            <button class="delete-btn" data-id="${conv.id}" title="删除对话">×</button>
        </div>
    `).join('');

    elements.conversationList.querySelectorAll('.conversation-item').forEach(item => {
        item.addEventListener('click', (e) => {
            if (!e.target.classList.contains('delete-btn')) {
                const id = parseInt(item.dataset.id);
                loadConversation(id);
            }
        });
    });

    elements.conversationList.querySelectorAll('.delete-btn').forEach(btn => {
        btn.addEventListener('click', async (e) => {
            e.stopPropagation();
            const id = parseInt(btn.dataset.id);
            if (confirm('确定要删除这个对话吗？')) {
                await deleteConversation(id);
            }
        });
    });
}

async function loadConversation(id) {
    state.currentConversationId = id;
    const conv = state.conversations.find(c => c.id === id);
    if (conv) {
        elements.currentTitle.textContent = conv.title;
    }

    try {
        const messages = await fetchAPI(`/conversations/${id}/messages`);
        renderMessages(messages);
    } catch (error) {
        console.error('Failed to load conversation:', error);
    }

    renderConversations();
}

function renderMessages(messages) {
    if (messages.length === 0) {
        showWelcomeScreen();
        return;
    }

    elements.chatContainer.innerHTML = messages.map(msg => {
        if (msg.role === 'system') return '';
        return createMessageHTML(msg.role, msg.content);
    }).join('');

    scrollToBottom();
}

function createMessageHTML(role, content, context = null) {
    const avatar = role === 'user' ? '👤' : '🤖';
    const contextBtn = context && context.length > 0 ? `
        <button class="message-context-btn" onclick='showContextPanel(${JSON.stringify(context).replace(/'/g, "&#39;")})'>
            📚 查看参考资料 (${context.length})
        </button>
    ` : '';

    return `
        <div class="message ${role}">
            <div class="message-avatar">${avatar}</div>
            <div>
                <div class="message-content">${escapeHtml(content)}</div>
                ${contextBtn}
            </div>
        </div>
    `;
}

function showWelcomeScreen() {
    elements.chatContainer.innerHTML = `
        <div class="welcome-screen">
            <div class="welcome-icon">🤖</div>
            <h2>欢迎使用 RAG 知识库助手</h2>
            <p>上传文档后，您可以向我提问关于文档内容的问题</p>
            <div class="feature-list">
                <div class="feature">📄 支持 TXT/Markdown 文档</div>
                <div class="feature">🔍 智能段落检索</div>
                <div class="feature">💬 上下文增强问答</div>
                <div class="feature">📊 实时知识库统计</div>
            </div>
        </div>
    `;
}

function showContextPanel(context) {
    state.currentContext = context;
    elements.contextList.innerHTML = context.map((item, index) => `
        <div class="context-item">
            <div class="context-item-score">相关度: ${(item.score * 100).toFixed(1)}%</div>
            <div class="context-item-content">${escapeHtml(item.content)}</div>
        </div>
    `).join('');
    elements.contextPanel.style.display = 'flex';
}

function escapeHtml(text) {
    const div = document.createElement('div');
    div.textContent = text;
    return div.innerHTML;
}

async function loadDocuments() {
    try {
        state.documents = await fetchAPI('/documents');
        renderDocuments();
    } catch (error) {
        console.error('Failed to load documents:', error);
    }
}

function renderDocuments() {
    if (state.documents.length === 0) {
        elements.documentList.innerHTML = '<div class="empty-state">暂无文档</div>';
        return;
    }

    elements.documentList.innerHTML = state.documents.map(doc => `
        <div class="document-item">
            <span class="document-item-title" title="${doc.title}">${escapeHtml(doc.title)}</span>
            <button class="delete-btn" data-id="${doc.id}" title="删除文档">×</button>
        </div>
    `).join('');

    elements.documentList.querySelectorAll('.delete-btn').forEach(btn => {
        btn.addEventListener('click', async () => {
            const id = parseInt(btn.dataset.id);
            if (confirm('确定要删除这个文档吗？相关的向量索引也会被删除。')) {
                await deleteDocument(id);
            }
        });
    });
}

async function uploadFiles(files) {
    for (const file of files) {
        if (!file.name.endsWith('.txt') && !file.name.endsWith('.md') && !file.name.endsWith('.markdown')) {
            showToast(`跳过不支持的文件: ${file.name}`, 'error');
            continue;
        }

        const formData = new FormData();
        formData.append('file', file);

        try {
            const response = await fetch(`${API_BASE}/upload`, {
                method: 'POST',
                body: formData
            });

            if (!response.ok) {
                throw new Error(`上传失败: ${file.name}`);
            }

            showToast(`上传成功: ${file.name}`, 'success');
        } catch (error) {
            showToast(error.message, 'error');
        }
    }

    await Promise.all([loadDocuments(), loadStats()]);
}

async function deleteDocument(id) {
    try {
        await fetchAPI(`/documents/${id}`, { method: 'DELETE' });
        showToast('文档已删除', 'success');
        await Promise.all([loadDocuments(), loadStats()]);
    } catch (error) {
        showToast('删除失败', 'error');
    }
}

async function deleteConversation(id) {
    try {
        await fetchAPI(`/conversations/${id}`, { method: 'DELETE' });
        showToast('对话已删除', 'success');
        if (state.currentConversationId === id) {
            newChat();
        }
        await loadConversations();
    } catch (error) {
        showToast('删除失败', 'error');
    }
}

function newChat() {
    state.currentConversationId = null;
    elements.currentTitle.textContent = '新对话';
    showWelcomeScreen();
    renderConversations();
}

async function sendMessage() {
    const question = elements.chatInput.value.trim();
    if (!question || state.isSending) return;

    state.isSending = true;
    elements.sendBtn.disabled = true;
    elements.chatInput.value = '';
    elements.chatInput.style.height = 'auto';

    if (elements.chatContainer.querySelector('.welcome-screen')) {
        elements.chatContainer.innerHTML = '';
    }

    elements.chatContainer.innerHTML += createMessageHTML('user', question);
    scrollToBottom();

    const typingDiv = document.createElement('div');
    typingDiv.className = 'message assistant';
    typingDiv.innerHTML = `
        <div class="message-avatar">🤖</div>
        <div class="typing-indicator">
            <div class="typing-dots">
                <div class="typing-dot"></div>
                <div class="typing-dot"></div>
                <div class="typing-dot"></div>
            </div>
        </div>
    `;
    elements.chatContainer.appendChild(typingDiv);
    scrollToBottom();

    try {
        const response = await fetchAPI('/chat', {
            method: 'POST',
            body: JSON.stringify({
                question,
                conversation_id: state.currentConversationId,
                top_k: 5
            })
        });

        typingDiv.remove();

        state.currentConversationId = response.conversation_id;
        elements.chatContainer.innerHTML += createMessageHTML('assistant', response.answer, response.context);
        
        await loadConversations();
        
        const conv = state.conversations.find(c => c.id === response.conversation_id);
        if (conv) {
            elements.currentTitle.textContent = conv.title;
        }

    } catch (error) {
        typingDiv.remove();
        elements.chatContainer.innerHTML += createMessageHTML('assistant', `抱歉，发生了错误: ${error.message}`);
        showToast('发送失败', 'error');
    }

    scrollToBottom();
    state.isSending = false;
    elements.sendBtn.disabled = false;
    elements.chatInput.focus();
}

function scrollToBottom() {
    elements.chatContainer.scrollTop = elements.chatContainer.scrollHeight;
}

function autoResizeTextarea() {
    elements.chatInput.style.height = 'auto';
    elements.chatInput.style.height = Math.min(elements.chatInput.scrollHeight, 200) + 'px';
}

function initEventListeners() {
    elements.sendBtn.addEventListener('click', sendMessage);

    elements.chatInput.addEventListener('keydown', (e) => {
        if (e.key === 'Enter' && !e.shiftKey) {
            e.preventDefault();
            sendMessage();
        }
    });

    elements.chatInput.addEventListener('input', autoResizeTextarea);

    elements.fileInput.addEventListener('change', (e) => {
        if (e.target.files.length > 0) {
            uploadFiles(Array.from(e.target.files));
            e.target.value = '';
        }
    });

    elements.newChatBtn.addEventListener('click', newChat);

    elements.refreshStatsBtn.addEventListener('click', () => {
        Promise.all([loadStats(), loadDocuments()]);
        showToast('已刷新', 'success');
    });

    elements.closeContextBtn.addEventListener('click', () => {
        elements.contextPanel.style.display = 'none';
    });

    document.addEventListener('dragover', (e) => {
        e.preventDefault();
    });

    document.addEventListener('drop', (e) => {
        e.preventDefault();
        if (e.dataTransfer.files.length > 0) {
            uploadFiles(Array.from(e.dataTransfer.files));
        }
    });
}

async function init() {
    initEventListeners();
    await Promise.all([
        loadStats(),
        loadConversations(),
        loadDocuments()
    ]);
}

init();
