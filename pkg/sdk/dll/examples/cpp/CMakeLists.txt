cmake_minimum_required(VERSION 3.10)
project(frpc_example CXX)

set(CMAKE_CXX_STANDARD 11)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

# Find frpc.dll in parent directories
set(FRPC_DLL_DIR "${CMAKE_SOURCE_DIR}/../..")

# Add executable (no direct linking to DLL, use runtime loading)
add_executable(example example.cpp)

# Copy DLL to output directory
add_custom_command(TARGET example POST_BUILD
    COMMAND ${CMAKE_COMMAND} -E copy_if_different
        "${FRPC_DLL_DIR}/frpc.dll"
        $<TARGET_FILE_DIR:example>
    COMMENT "Copying frpc.dll to output directory"
)

# Windows specific
if(WIN32)
    target_compile_definitions(example PRIVATE UNICODE _UNICODE)
endif()
